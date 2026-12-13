package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"workbuddy_local_proxy/internal/chat"
	"workbuddy_local_proxy/internal/upstream"
)

func TestProxySelection(t *testing.T) {
	for input, want := range map[string]int{
		"127.0.0.1:8888": 8888, "http://localhost:8888": 8888, "HTTP=127.0.0.1:9000; HTTPS=127.0.0.1:9876; SOCKS=127.0.0.1:8811": 9876,
		"https=127.0.0.1:5;https=127.0.0.1:6": 0, "http=127.0.0.1:8888": 0,
		"127.0.0.1:99999": 0, "127.0.0.1:+80": 0, "127.0.0.1:0": 0, "127.0.0.2:8080": 0, "user@localhost:8080": 0,
		"local.invalid:8080": 0, "socks://localhost:1234": 0, "https://127.0.0.1:443": 0, "http://localhost:8080/pac": 0,
	} {
		if got := localHTTPPort(input); got != want {
			t.Errorf("%s: %d", input, got)
		}
	}
	for _, tc := range []struct {
		detected int
		input    string
		want     int
	}{
		{9000, "\r\n", 9000}, {9000, "8080\n", 8080}, {8765, "\n", 0}, {0, "8765\n", 0}, {0, " 9876 \r\n", 9876},
		{9000, "", 0}, {0, "\n", 0}, {0, "xyz\n", 0}, {0, "-1\n", 0}, {0, "65536\n", 0},
	} {
		if got := chooseProxyPort(8765, tc.detected, strings.NewReader(tc.input), io.Discard); got != tc.want {
			t.Errorf("%+v got %d", tc, got)
		}
	}
	if upstream.Transport(0).Proxy != nil {
		t.Fatal("default route uses a proxy")
	}
}

// Test both CONNECT rejection and a successful TLS connection entirely
// on loopback. The fake upstream's certificate is trusted only in this test.
func TestLoopbackHTTPProxy(t *testing.T) {
	origin := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" || r.Header.Get("Authorization") != "Bearer local-fixture" {
			t.Error("upstream request mismatch")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, "{}")
	}))
	defer origin.Close()
	for _, reject := range []bool{true, false} {
		relay := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != "CONNECT" || r.Host != "api.openai.com:443" || r.Header.Get("Authorization") != "" || r.Header.Get("Proxy-Authorization") != "" {
				t.Error("unexpected tunnel headers")
				http.Error(w, "unexpected", 403)
				return
			}
			if reject {
				http.Error(w, "local-only rejection", 407)
				return
			}
			dst, err := net.DialTimeout("tcp", origin.Listener.Addr().String(), 3*time.Second)
			if err != nil {
				t.Error(err)
				return
			}
			defer dst.Close()
			src, rw, err := w.(http.Hijacker).Hijack()
			if err != nil {
				t.Error(err)
				return
			}
			defer src.Close()
			_, _ = io.WriteString(src, "HTTP/1.1 200 Connection Established\r\n\r\n")
			go func() { _, _ = io.Copy(dst, rw.Reader); dst.Close() }()
			_, _ = io.Copy(src, dst)
		}))
		port := relay.Listener.Addr().(*net.TCPAddr).Port
		tr := upstream.Transport(port)
		if tr.TLSClientConfig != nil && tr.TLSClientConfig.InsecureSkipVerify {
			t.Fatal("TLS verification disabled")
		}
		tr.TLSClientConfig = &tls.Config{RootCAs: origin.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs, ServerName: "127.0.0.1"}
		tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
			if addr != relay.Listener.Addr().String() {
				t.Errorf("escaped relay: %s", addr)
				return nil, context.Canceled
			}
			return (&net.Dialer{}).DialContext(ctx, network, addr)
		}
		const host = "127.0.0.1:8765"
		p := chat.New(host, tr, port)
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		w := httptest.NewRecorder()
		req := httptest.NewRequestWithContext(ctx, "GET", "/v1/models", nil)
		req.Host = host
		req.Header.Set("Authorization", "Bearer local-fixture")
		p.ServeHTTP(w, req)
		status := httptest.NewRecorder()
		health := httptest.NewRequest("GET", "/healthz", nil)
		health.Host = host
		p.ServeHTTP(status, health)
		var snapshot struct {
			LastIssue string `json:"last_issue"`
			ProxyPort int    `json:"proxy_port"`
		}
		if json.Unmarshal(status.Body.Bytes(), &snapshot) != nil || snapshot.ProxyPort != port {
			t.Fatal("incorrect proxy port on the status page")
		}
		cancel()
		tr.CloseIdleConnections()
		relay.Close()
		if reject {
			if w.Code != 502 || snapshot.LastIssue != "network_proxy" || strings.Contains(w.Body.String(), "local-only") {
				t.Fatal(w.Code, snapshot)
			}
		} else if w.Code != 200 || w.Body.String() != "{}" {
			t.Fatal(w.Code, snapshot)
		}
	}
}
