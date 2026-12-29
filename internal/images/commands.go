// Package images exposes local, consent-gated OpenAI and Gemini generators over stdio MCP.
package images

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"runtime"
	"strconv"
	"strings"

	"workbuddy_local_proxy/internal/bridge"
	"workbuddy_local_proxy/internal/upstream"
)

func validatePort(port int) error {
	if port < 0 || port > 65535 {
		return errors.New("无效的 HTTP 代理端口。")
	}
	return nil
}

// ProbeEnv selects a discovery-only child for the Windows desktop self-check.
// It cannot generate images or publish a live client connection.
const ProbeEnv = "WORKBUDDY_LOCAL_PROXY_MCP_PROBE"

// Serve never starts the HTTP listener. Discovery needs no credentials.
// A standalone call needs a saved desktop grant and a fresh local approval.
func Serve(port int, desktop bool) error {
	if err := validatePort(port); err != nil {
		return err
	}
	if runtime.GOOS == "windows" && os.Getenv(ProbeEnv) == "1" {
		return serveImageMCP(context.Background(), os.Stdin, os.Stdout, nil, nil)
	}
	tr := upstream.Transport(port)
	defer tr.CloseIdleConnections()
	home, _ := os.UserHomeDir()
	g := imageGenerator{home: home, transport: tr, credential: readImageCredential, confirm: confirmImage}
	generate := func(ctx context.Context, a imageArgs) (string, error) {
		// Explicit per-connector proxy routes keep their independent credential.
		if port == 0 {
			path, err := bridge.Generate(ctx, a.Prompt, a.Shape, a.gemini)
			if !errors.Is(err, bridge.ErrOffline) {
				return path, err
			}
			// Only a verified offline result permits standalone generation.
			// A rejected or interrupted bridge request is never resubmitted.
			return g.standalone(ctx, a, desktop)
		}
		if a.gemini {
			// Never consult Windows' independent OpenAI credential for Google.
			return "", errors.New("Nano Banana 需要打开 WorkBuddy Proxy 桌面应用，并使用不带 -proxy-port 的连接器。")
		}
		return g.generate(ctx, a)
	}
	return serveImageMCP(context.Background(), os.Stdin, os.Stdout, generate, func() func() { return signalConnected(port) })
}

// Standalone calls never inherit a desktop session's skip-confirmation setting.
func (g imageGenerator) standalone(ctx context.Context, a imageArgs, desktop bool) (string, error) {
	b, err := g.savedSources()
	if err != nil {
		return "", err
	}
	g.binding = b.forProvider(a.gemini)
	if g.binding == (modelBinding{}) && (desktop || a.gemini) {
		return "", errors.New("请先打开 WorkBuddy Proxy，或在「密钥来源」选择对应模型并保存授权。")
	}
	return g.generate(ctx, a)
}

// Config returns a key-free stdio configuration for the running executable.
func Config(port int) (string, error) {
	if err := validatePort(port); err != nil {
		return "", err
	}
	path, err := os.Executable()
	if err != nil {
		return "", errors.New("无法定位程序，请解压到固定目录后再运行。")
	}
	return imageConfig(path, port), nil
}

func imageConfig(executable string, port int) string {
	args := []string{"-image-mcp"}
	if port != 0 {
		args = append(args, "-proxy-port", strconv.Itoa(port))
	}
	encoded, _ := json.MarshalIndent(map[string]any{
		"mcpServers": map[string]any{
			"openai-images": map[string]any{"type": "stdio", "command": executable, "args": args},
		},
	}, "", "  ")
	return string(encoded)
}

// Setup prompts for a credential and copies the non-secret connector JSON.
func Setup(port int) error {
	config, err := Config(port)
	if err != nil {
		return err
	}
	if runtime.GOOS != "windows" {
		return errors.New("当前生图向导仅支持 Windows。")
	}
	fmt.Println("OpenAI 生图 · 设置向导")
	fmt.Println("请保留程序所在目录。移动后请重新导入配置。")
	fmt.Println("将密钥保存到当前用户的 Windows 凭据管理器。本步骤不联网、不生图。")
	fmt.Println("完成后会将不含密钥的连接器 JSON 复制到剪贴板。")
	fmt.Print("\n粘贴 OpenAI API Key 并按 Enter（输入不显示，直接回车可复用已保存的生图密钥）> ")
	key, err := readHiddenKey()
	fmt.Println()
	if err != nil {
		return err
	}
	if key == "" {
		saved, err := readImageCredential()
		if err != nil || !validImageKey(saved) {
			return errors.New("没有找到可复用的生图密钥，请重新运行 wbproxy images 或 Setup-Images.cmd 并填写密钥。")
		}
	} else {
		if !validImageKey(key) {
			return errors.New("密钥格式无效，请确认复制了完整的密钥，再重新运行生图向导。")
		}
		if err := saveImageCredential(key); err != nil {
			return err
		}
	}
	fmt.Println("\n生图凭据已就绪。尚未向 OpenAI 验证权限或额度。")
	if copyImageConfig(config) {
		fmt.Println("已复制连接器 JSON（不含密钥）。")
	} else {
		fmt.Println("未能自动复制，请手动复制下方完整 JSON，包含首尾大括号。不要粘贴密钥。")
	}
	fmt.Println(config)
	fmt.Println("\n1. WorkBuddy → 连接器 → 自定义连接器，粘贴以上 JSON 并保存。")
	fmt.Println("2. 新建对话，指定只用 openai_generate_image，禁用替代工具和自动重试。")
	fmt.Println("3. 独立运行时每次弹窗确认。通过桌面应用生图时遵循其确认选项。每次 1 张，消耗 OpenAI API 额度。")
	fmt.Println("   请拒绝 WorkBuddy 内置 ImageGen 扣积分请求。图片保存到用户主目录的 WorkBuddy Images。")
	return nil
}

// RemoveKey deletes only this user's saved image key, after confirmation.
func RemoveKey() error {
	if runtime.GOOS != "windows" {
		return errors.New("生图密钥管理仅支持 Windows。")
	}
	fmt.Println("仅删除当前 Windows 用户的本工具生图密钥。保留已有图片、WorkBuddy 聊天配置和 OpenAI 账号密钥。")
	fmt.Print("输入 Y 并按 Enter 确认，其他输入取消 > ")
	var choice string
	if _, err := fmt.Scanln(&choice); err != nil || !strings.EqualFold(choice, "y") {
		fmt.Println("已取消。")
		return nil
	}
	if err := deleteImageCredential(); err != nil {
		return err
	}
	fmt.Println("已移除本机生图密钥。如不再使用，请在 WorkBuddy 中删除 openai-images 连接器。")
	return nil
}
