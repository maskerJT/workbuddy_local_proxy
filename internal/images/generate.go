package images

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"workbuddy_local_proxy/internal/buildinfo"
	"workbuddy_local_proxy/internal/upstream"
)

const (
	imageModel     = "gpt-image-2.5-flare"
	maxImagePrompt = 4000
	maxImageJSON   = 32 << 20
	imageFolder    = "WorkBuddy Images"
)

type imageArgs struct {
	Prompt string `json:"prompt"`
	Shape  string `json:"shape,omitempty"`
	gemini bool   // Set only by the selected tool, never by the arguments.
}

func (a imageArgs) provider() string {
	if a.gemini {
		return "Google Gemini"
	}
	return "OpenAI"
}

func (a imageArgs) details() string {
	if a.gemini {
		return a.provider() + " · " + geminiImageModel + " · 1K · " + a.aspectRatio()
	}
	return a.provider() + " · " + imageModel + " · " + a.size() + " · medium"
}

func (a imageArgs) size() string {
	switch a.Shape {
	case "", "square":
		return "1024x1024"
	case "landscape":
		return "1536x1024"
	case "portrait":
		return "1024x1536"
	}
	return ""
}

type imageGenerator struct {
	transport    http.RoundTripper
	home         string
	credential   func() (string, error)
	binding      modelBinding
	loadBindings func() (bindings, error)
	confirm      func(context.Context, imageArgs) bool
}

func (g imageGenerator) savedSources() (bindings, error) {
	if g.loadBindings != nil {
		return g.loadBindings()
	}
	return currentBindings()
}

func validImageKey(key string) bool {
	// Accept opaque bearer tokens, but not surrounding quotes, whitespace or headers.
	if len(key) < 12 || len(key) > 1280 || !strings.HasPrefix(key, "sk-") {
		return false
	}
	for _, c := range key {
		if c < 33 || c > 126 || c == '"' || c == '\'' {
			return false
		}
	}
	return true
}

func (g imageGenerator) generate(ctx context.Context, a imageArgs) (string, error) {
	if !utf8.ValidString(a.Prompt) || strings.TrimSpace(a.Prompt) == "" || utf8.RuneCountInString(a.Prompt) > maxImagePrompt ||
		strings.ContainsRune(a.Prompt, 0) || a.size() == "" {
		return "", errors.New("请提供 1 到 4000 字的提示词和有效画幅。")
	}
	if !filepath.IsAbs(g.home) {
		return "", errors.New("无法定位用户主目录。")
	}
	if ctx.Err() != nil {
		return "", errors.New("已取消，尚未调用生图接口。")
	}
	// A bound key is resolved afresh after confirmation, so an on-disk
	// revocation or account switch while the dialog is open cannot be missed.
	var key string
	if g.binding == (modelBinding{}) {
		var err error
		key, err = g.credential()
		if a.gemini {
			if err != nil || !upstream.ValidGeminiKey(key) {
				return "", errors.New("没有可用的 Google API 密钥，请开启密钥复用并用 Gemini 成功发送一条普通对话。")
			}
		} else if err != nil || !validImageKey(key) {
			return "", errors.New("没有可用的独立生图凭据。可在 WorkBuddy Proxy 中开启本次复用并成功对话一次，或使用 wbproxy images 配置独立密钥。")
		}
	}
	if !g.confirm(ctx, a) || ctx.Err() != nil {
		return "", errors.New("生图未获本机授权或已取消，没有发送请求。")
	}
	if g.binding != (modelBinding{}) {
		b, err := g.savedSources()
		if err != nil || b.forProvider(a.gemini) != g.binding {
			return "", errBinding
		}
		key, err = g.binding.resolve(g.home, a.gemini)
		if err != nil {
			return "", err
		}
	}
	// Test writability before billing. A forced exit during the request or
	// a partial write must never expose an empty or incomplete PNG.
	dir := filepath.Join(g.home, imageFolder)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", errors.New("无法创建 WorkBuddy Images 文件夹，尚未调用生图接口。")
	}
	file, err := os.CreateTemp(dir, a.provider()+"-"+time.Now().Format("20060102-150405")+"-*.part")
	if err != nil {
		return "", errors.New("无法写入 WorkBuddy Images 文件夹，尚未调用生图接口。")
	}
	temp := file.Name()
	defer os.Remove(temp)
	defer file.Close()
	data, err := g.request(ctx, key, a)
	if err != nil {
		return "", err
	}
	if ctx.Err() != nil {
		return "", errors.New("请求已取消，可能已计费。")
	}
	name := strings.TrimSuffix(temp, ".part") + ".png"
	if _, err = file.Write(data); err == nil {
		err = file.Close()
	}
	if err == nil {
		err = publishImage(temp, name)
	}
	if err != nil {
		return "", errors.New("已收到图片但保存失败，可能已计费。请检查磁盘空间。")
	}
	return name, nil
}

func (g imageGenerator) request(ctx context.Context, key string, a imageArgs) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Minute)
	defer cancel()
	var body []byte
	var address string
	if a.gemini {
		address = upstream.GoogleBaseURL + "/v1beta/models/" + geminiImageModel + ":generateContent"
		body = a.geminiBody()
	} else {
		address = upstream.BaseURL + "/v1/images/generations"
		body, _ = json.Marshal(map[string]any{
			"model": imageModel, "n": 1, "prompt": a.Prompt, "size": a.size(),
			"quality": "medium", "output_format": "png",
		})
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, address, bytes.NewReader(body))
	if err != nil {
		return nil, errors.New("无法准备生图请求。")
	}
	if a.gemini {
		req.Header.Set("x-goog-api-key", key)
	} else {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "WorkBuddyLocalProxy/"+buildinfo.Version)
	// A single POST. No API host overrides, redirects, or application retries.
	res, err := g.transport.RoundTrip(req)
	if err != nil {
		return nil, fmt.Errorf("生图连接失败（%s），请检查网络或 TUN。请求可能已计费。", upstream.Issue(err))
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		if a.gemini {
			return nil, geminiImageHTTPError(res.StatusCode)
		}
		return nil, imageHTTPError(res.StatusCode)
	}
	invalid := errors.New(a.provider() + " 未返回有效的单张图片。请求可能已计费。")
	media, _, _ := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if media != "application/json" || res.ContentLength > maxImageJSON {
		return nil, invalid
	}
	buf, err := io.ReadAll(io.LimitReader(res.Body, maxImageJSON+1))
	if err != nil || len(buf) > maxImageJSON {
		return nil, invalid
	}
	if a.gemini {
		if data := geminiPNG(buf); data != nil {
			return data, nil
		}
		return nil, invalid
	}
	var result struct {
		Data []struct {
			PNG []byte `json:"b64_json"`
		} `json:"data"`
	}
	if json.Unmarshal(buf, &result) != nil || len(result.Data) != 1 {
		return nil, invalid
	}
	data := result.Data[0].PNG
	// Check dimensions before decoding so a malformed response cannot force
	// an unbounded allocation. Keep the original encoded file unmodified.
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || fmt.Sprintf("%dx%d", cfg.Width, cfg.Height) != a.size() {
		return nil, invalid
	}
	r := bytes.NewReader(data)
	if _, err = png.Decode(r); err != nil || r.Len() != 0 {
		return nil, invalid
	}
	return data, nil
}

func imageHTTPError(code int) error {
	var note string
	switch code {
	case 400, 422:
		note = "请检查提示词、内容政策和图像模型可用性。"
	case 401:
		note = "请通过 wbproxy images 或 Setup-Images.cmd 更新生图密钥。"
	case 403, 404:
		note = "请检查该项目的图像模型权限和组织验证状态。"
	case 429:
		note = "请检查 OpenAI API 组织的额度和速率限制。"
	default:
		note = "请检查 OpenAI 服务和网络。"
	}
	return fmt.Errorf("OpenAI 生图未完成（HTTP %d）。%s", code, note)
}
