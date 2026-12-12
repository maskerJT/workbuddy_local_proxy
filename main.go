package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"time"
)

const version = "v0.1.0"

func main() {
	prepareConsole()
	port := flag.Int("port", 8765, "本机端口 (1–65535)")
	check := flag.Bool("check", false, "运行离线自检后退出")
	noBrowser := flag.Bool("no-browser", false, "只启动代理，不打开浏览器")
	printVersion := flag.Bool("version", false, "显示版本")
	flag.Parse()
	fmt.Println("WorkBuddy Local Proxy", version)
	if *printVersion {
		return
	}
	if !selfCheck() {
		fatal("离线自检失败，代理未启动。请重新下载完整版本。")
	}
	fmt.Println("离线自检通过 · JSON 与流式响应正常 · 未调用 OpenAI")
	if *check {
		return
	}
	if *port < 1 || *port > 65535 {
		fatal("端口应为 1 到 65535 之间的整数。")
	}
	host := net.JoinHostPort("127.0.0.1", strconv.Itoa(*port))
	page := "http://" + host + "/"
	listener, err := net.Listen("tcp4", host)
	if err != nil {
		fatal(fmt.Sprintf("端口 %d 无法使用。请先检查是否已打开另一个代理窗口。\n如果无法确认端口被谁占用，请勿向该地址发送密钥。\n可在命令行指定其他端口，例如 -port 18765，并同步修改 WorkBuddy 地址。", *port))
	}
	defer listener.Close()
	transport := directTransport()
	defer transport.CloseIdleConnections()
	server := &http.Server{
		Handler:           newProxy(host, transport),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       2 * time.Minute,
		WriteTimeout:      maxDuration + time.Minute,
		IdleTimeout:       90 * time.Second,
		MaxHeaderBytes:    32 << 10,
		ErrorLog:          log.New(io.Discard, "", 0),
	}
	fmt.Printf("\n配置和运行状态   %s\nWorkBuddy 地址   %sv1\n", page, page)
	fmt.Println("\n请保持此窗口运行，可以最小化。按 Ctrl+C 停止。")
	fmt.Println("仅供本机使用。请只在 WorkBuddy 中输入 OpenAI API Key。")
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()
	if !*noBrowser {
		openPage(page)
	}
	select {
	case <-ctx.Done():
		fmt.Println("正在停止…")
		timeout, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if server.Shutdown(timeout) != nil {
			_ = server.Close()
		}
	case err := <-done:
		if !errors.Is(err, http.ErrServerClosed) {
			fatal("本机服务异常退出，请重新启动。")
		}
	}
}

func fatal(message string) {
	fmt.Fprintln(os.Stderr, message)
	pauseOnError()
	os.Exit(1)
}

// Exercise the two code paths with synthetic data, without a key or network.
func selfCheck() bool {
	const sample = `{"usage":{"input_tokens_details":{"cache_write_tokens_details":{"ttl_12h_tokens":4},"cached_tokens":7}}}`
	const expected = `{"usage":{"input_tokens_details":{"cached_tokens":7}}}`
	got, ok := normalizeJSON([]byte(sample))
	if !ok || !bytes.Equal(got, []byte(expected)) {
		return false
	}
	event := func(body string) string { return "data: {\"response\":" + body + "}\n\ndata: [DONE]\n\n" }
	dst := httptest.NewRecorder()
	n, err := forwardSSE(dst, strings.NewReader(event(sample)))
	return err == nil && n == 1 && dst.Flushed && dst.Body.String() == event(expected)
}
