package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

var errProxyRejected = errors.New("local proxy rejected CONNECT")

func outboundTransport(port int) *http.Transport {
	t := directTransport()
	if port != 0 {
		t.Proxy = http.ProxyURL(&url.URL{Scheme: "http", Host: net.JoinHostPort("127.0.0.1", strconv.Itoa(port))})
		t.OnProxyConnectResponse = func(_ context.Context, _ *url.URL, _ *http.Request, r *http.Response) error {
			if r.StatusCode != http.StatusOK {
				return errProxyRejected
			}
			return nil
		}
	}
	return t
}

func validProxyPort(port, listener int) bool {
	return port > 0 && port <= 65535 && port != listener
}

func parsePort(s string) int {
	if len(s) == 0 || len(s) > 5 || strings.Trim(s, "0123456789") != "" {
		return 0
	}
	port, err := strconv.Atoi(s)
	if err != nil || !validProxyPort(port, 0) {
		return 0
	}
	return port
}

// Windows supports a single proxy or per-scheme entries. We only use
// the port of an explicit loopback HTTP proxy for HTTPS traffic. Never
// use credentials, PAC, DNS lookups, remote hosts or autodiscovery.
func localHTTPPort(setting string) int {
	setting = strings.ToLower(strings.TrimSpace(setting))
	if strings.ContainsAny(setting, "=;") {
		var selected string
		for _, entry := range strings.Split(setting, ";") {
			key, value, ok := strings.Cut(entry, "=")
			if !ok || strings.TrimSpace(key) != "https" {
				continue
			}
			if selected != "" {
				return 0
			}
			selected = strings.TrimSpace(value)
		}
		setting = selected
	}
	host, port, err := net.SplitHostPort(strings.TrimPrefix(setting, "http://"))
	if err != nil || (host != "127.0.0.1" && host != "localhost") {
		return 0
	}
	return parsePort(port)
}

func chooseProxyPort(listener, detected int, input io.Reader, out io.Writer) int {
	fmt.Fprintln(out, "请仅使用自己信任的本机网络软件，确认 HTTP 或混合端口。此处不要填写 API Key。")
	if validProxyPort(detected, listener) {
		fmt.Fprintf(out, "检测到 Windows 本机代理 127.0.0.1:%d。按 Enter 使用，或输入其他端口号。\n", detected)
	} else {
		detected = 0
		fmt.Fprintln(out, "未找到可用的 Windows 本机 HTTP 代理设置。请从网络软件中查看 HTTP / Mixed 端口。")
	}
	fmt.Fprintf(out, "端口号（不能是 %d，按 Ctrl+C 退出）> ", listener)
	line, err := bufio.NewReader(io.LimitReader(input, 64)).ReadString('\n')
	if err != nil {
		return 0
	}
	line = strings.TrimSpace(line)
	if line == "" {
		return detected
	}
	port := parsePort(line)
	if !validProxyPort(port, listener) {
		return 0
	}
	return port
}
