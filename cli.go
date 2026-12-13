package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"path/filepath"
	"strconv"
	"strings"

	"workbuddy_local_proxy/internal/buildinfo"
)

const defaultPort = 8765

type options struct {
	command         string
	port, proxyPort int
	noBrowser       bool
}

func (o options) host() string { return net.JoinHostPort("127.0.0.1", strconv.Itoa(o.port)) }

// Both spellings share one dispatcher. Keep the flags used by previous ZIPs
// and by MCP clients, even after upgrading the installed executable.
var commands = []struct{ name, legacy, usage string }{
	{"start", "", "启动聊天代理，已开 TUN 可直接用"},
	{"proxy", "use-proxy", "通过本机 HTTP 代理启动聊天"},
	{"status", "", "在浏览器打开本机状态页"},
	{"images", "setup-images", "设置生图凭据并复制连接器配置"},
	{"image-config", "image-config", "显示不含密钥的 MCP 配置"},
	{"remove-key", "remove-images-key", "确认后删除本机生图凭据"},
	{"check", "check", "离线自检聊天与生图连接器"},
	{"version", "version", "显示版本"},
	{"help", "", "显示帮助"},
	{"mcp", "image-mcp", "以标准输入输出运行生图工具（由 WorkBuddy 启动）"},
}

var errCommand = errors.New("命令或参数不正确。运行 wbproxy help 查看用法，请勿将密钥作为参数。")

func parseCommand(program string, args []string) (options, error) {
	var opts options
	file := strings.ToLower(filepath.Base(program))
	if len(args) == 0 && (file == "wbproxy" || file == "wbproxy.exe") {
		opts.command = "help"
	}
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		opts.command = strings.ToLower(args[0])
		args = args[1:]
	}
	fs := flag.NewFlagSet("wbproxy", flag.ContinueOnError)
	// Avoid echoing unknown arguments, which could include a pasted secret.
	fs.SetOutput(io.Discard)
	fs.IntVar(&opts.port, "port", defaultPort, "")
	fs.IntVar(&opts.proxyPort, "proxy-port", 0, "")
	fs.BoolVar(&opts.noBrowser, "no-browser", false, "")
	for _, cmd := range commands {
		if cmd.legacy == "" {
			continue
		}
		fs.BoolFunc(cmd.legacy, "", func(value string) error {
			enabled, err := strconv.ParseBool(value)
			if err != nil || opts.command != "" {
				return errCommand
			}
			if enabled {
				opts.command = cmd.name
			}
			return nil
		})
	}
	if err := fs.Parse(args); errors.Is(err, flag.ErrHelp) {
		return options{command: "help"}, nil
	} else if err != nil || fs.NArg() != 0 {
		return options{}, errCommand
	}
	if opts.command == "" {
		opts.command = "start"
	}
	if opts.port < 1 || opts.port > 65535 || opts.proxyPort < 0 || opts.proxyPort > 65535 {
		return options{}, errors.New("端口必须在 1 至 65535 之间，网络代理端口 0 表示直连。")
	}
	switch opts.command {
	case "start", "proxy":
		if opts.proxyPort > 0 && (opts.command == "proxy" || opts.proxyPort == opts.port) {
			return options{}, errors.New("请指定与监听端口不同的 HTTP 代理端口，或运行 wbproxy proxy 交互选择。")
		}
	case "status":
		if opts.proxyPort != 0 || opts.noBrowser {
			return options{}, errCommand
		}
	case "images", "image-config", "mcp":
		if opts.port != defaultPort || opts.noBrowser {
			return options{}, errCommand
		}
	case "version", "check", "remove-key", "help":
		if opts.port != defaultPort || opts.noBrowser || opts.proxyPort != 0 {
			return options{}, errCommand
		}
	default:
		return options{}, errCommand
	}
	return opts, nil
}

func printHelp(out io.Writer) {
	fmt.Fprintln(out, "WorkBuddy Local Proxy", buildinfo.Version)
	fmt.Fprintln(out, "用法  wbproxy <命令> [选项]")
	for _, cmd := range commands {
		fmt.Fprintf(out, "  %-14s %s\n", cmd.name, cmd.usage)
	}
	fmt.Fprintln(out, "\n  --port N        聊天监听或状态页端口，默认 8765")
	fmt.Fprintln(out, "  --no-browser    启动聊天时不打开状态页")
	fmt.Fprintln(out, "  --proxy-port N  通过已知本机 HTTP 端口连接 OpenAI，默认直连")
	fmt.Fprintln(out, "\n不要把密钥写在命令行。配置生图请运行 wbproxy images。")
}
