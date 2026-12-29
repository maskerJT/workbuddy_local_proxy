// WorkBuddy Local Proxy has two entry points into the same executable.
// Double-clicking the desktop app starts chat. "wbproxy" shows command help.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"

	"workbuddy_local_proxy/internal/buildinfo"
	"workbuddy_local_proxy/internal/chat"
	"workbuddy_local_proxy/internal/images"
)

// Set only on desktop GUI targets. The same file is a silent stdio
// connector when WorkBuddy runs it with -image-mcp.
var desktopBuild string

func main() {
	if desktopBuild == "1" && (len(os.Args) == 1 || (len(os.Args) == 4 && os.Args[1] == "--after-update")) {
		runDesktop()
		return
	}
	opts, err := parseCommand(os.Args[0], os.Args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	// Never mix the human-facing console with the stdio protocol.
	if opts.command == "mcp" {
		enableStandaloneConsent()
		if err := images.Serve(opts.proxyPort, desktopBuild == "1"); err != nil {
			os.Exit(1)
		}
		return
	}
	prepareConsole()
	if err = run(opts, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		if len(os.Args) == 1 {
			pauseOnError()
		}
		os.Exit(1)
	}
}

func run(opts options, out io.Writer) error {
	switch opts.command {
	case "help":
		printHelp(out)
	case "version":
		fmt.Fprintln(out, "WorkBuddy Local Proxy", buildinfo.Version)
	case "check":
		if !chat.SelfCheck() {
			return errors.New("聊天代理自检失败。")
		}
		if !images.SelfCheck() {
			return errors.New("生图连接器自检失败。")
		}
		fmt.Fprintln(out, "离线自检通过 · JSON、流式响应、MCP 握手和工具发现正常 · 未读取密钥或调用模型服务")
	case "status":
		openPage("http://" + opts.host() + "/")
	case "remove-key":
		return images.RemoveKey()
	case "images":
		return images.Setup(opts.proxyPort)
	case "image-config":
		config, err := images.Config(opts.proxyPort)
		if err != nil {
			return err
		}
		fmt.Fprintln(out, config)
	case "proxy", "start":
		if opts.command == "proxy" {
			opts.proxyPort = chooseProxyPort(opts.port, systemProxyPort(), os.Stdin, out)
			if opts.proxyPort == 0 {
				return errors.New("未选择可用的本机 HTTP 代理端口。")
			}
		}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		defer stop()
		return serveChat(ctx, opts, out)
	default:
		return errCommand
	}
	return nil
}
