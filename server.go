package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"time"

	"workbuddy_local_proxy/internal/buildinfo"
	"workbuddy_local_proxy/internal/chat"
	"workbuddy_local_proxy/internal/upstream"
)

func serveChat(ctx context.Context, opts options, out io.Writer) error {
	if !chat.SelfCheck() {
		return errors.New("聊天代理自检失败，未启动。")
	}
	host := opts.host()
	listener, err := net.Listen("tcp4", host)
	if err != nil {
		return fmt.Errorf("无法监听 %s。请确认旧窗口是否仍在运行，或用 wbproxy start --port 18765 并同步修改 WorkBuddy 地址。确认前请勿发送密钥。", host)
	}
	defer listener.Close()
	transport := upstream.Transport(opts.proxyPort)
	defer transport.CloseIdleConnections()
	server := localServer(chat.New(host, transport, opts.proxyPort))
	page := "http://" + host + "/"
	fmt.Fprintln(out, "WorkBuddy Local Proxy", buildinfo.Version, "· 离线自检通过")
	fmt.Fprintf(out, "配置和运行状态   %s\nGPT 地址         %sv1\nGemini 地址      %sgemini/v1\n", page, page, page)
	if opts.proxyPort > 0 {
		fmt.Fprintf(out, "本机 HTTP 代理   127.0.0.1:%d\n", opts.proxyPort)
	}
	fmt.Fprintln(out, "请保留此窗口。按 Ctrl+C 停止。聊天密钥只填在 WorkBuddy 中。")
	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()
	if !opts.noBrowser {
		openPage(page)
	}
	select {
	case <-ctx.Done():
		timeout, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if server.Shutdown(timeout) != nil {
			_ = server.Close()
		}
	case err := <-done:
		if !errors.Is(err, http.ErrServerClosed) {
			return errors.New("本机服务异常退出，请重新启动。")
		}
	}
	return nil
}

func localServer(handler http.Handler) *http.Server {
	return &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       2 * time.Minute,
		WriteTimeout:      chat.MaxDuration + time.Minute,
		IdleTimeout:       90 * time.Second,
		MaxHeaderBytes:    1 << 20,
		ErrorLog:          log.New(io.Discard, "", 0),
	}
}
