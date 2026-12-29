package bridge

import (
	"context"
	"errors"
	"io"
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sample.png")
	for _, tc := range []struct {
		path string
		err  error
		want string
	}{
		{path, SafeError(nil), ""},
		{path, errors.New("sensitive internal detail"), errFailed.Error()},
		{"", SafeError(errors.New("已取消")), "已取消"},
		{"", SafeError(errors.New("sk-test-secret")), errFailed.Error()},
		{"relative.png", nil, errFailed.Error()},
	} {
		a, b := net.Pipe()
		go handle(t.Context(), a, func(_ context.Context, prompt, shape string) (string, error) {
			if prompt != "红色\n圆" || shape != "square" {
				t.Error("bad request")
			}
			return tc.path, tc.err
		})
		got, err := exchange(t.Context(), b, request{Prompt: "红色\n圆", Shape: "square"})
		if tc.want == "" {
			if got != path || err != nil {
				t.Fatal("round trip failed")
			}
		} else if got != "" || err == nil || err.Error() != tc.want || errors.Is(err, ErrOffline) {
			t.Fatal("unsafe error or fallback")
		}
	}
}

func TestDropMalformed(t *testing.T) {
	for _, line := range []string{
		`{"prompt":"","shape":""}`,
		`{"prompt":"test","shape":"bad"}`,
		`{"prompt":"test","shape":"","other":true}`,
		`{"prompt":"a","prompt":"b","shape":""}`,
		`{"prompt":"` + strings.Repeat("a", 4001) + `","shape":""}`,
		strings.Repeat("a", 65536),
	} {
		a, b := net.Pipe()
		done := make(chan struct{})
		go func() {
			defer close(done)
			handle(t.Context(), a, func(context.Context, string, string) (string, error) {
				t.Error("invalid input reached generator")
				return "", nil
			})
		}()
		io.WriteString(b, line+"\n")
		b.Close()
		<-done
	}
}

func TestClientCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	a, b := net.Pipe()
	done := make(chan struct{})
	go handle(t.Context(), a, func(job context.Context, _, _ string) (string, error) {
		cancel()
		<-job.Done()
		close(done)
		return "", job.Err()
	})
	if _, err := exchange(ctx, b, request{Prompt: "test"}); err == nil || errors.Is(err, ErrOffline) {
		t.Fatal("unexpected fallback")
	}
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("generator did not cancel")
	}
}

func TestProviderSurvivesBridge(t *testing.T) {
	for _, google := range []bool{false, true} {
		a, b := net.Pipe()
		go handle(t.Context(), a, func(ctx context.Context, prompt, shape string) (string, error) {
			if IsGemini(ctx) != google || prompt != "sample" || shape != "portrait" {
				t.Error("incorrect provider or arguments")
			}
			return "", SafeError(errors.New("AIzafake"))
		})
		_, err := exchange(t.Context(), b, request{Prompt: "sample", Shape: "portrait", Gemini: google})
		if err == nil || err.Error() != errFailed.Error() {
			t.Fatal("exposed upstream secret")
		}
	}
}

func TestOldBridgeRejectsGemini(t *testing.T) {
	a, b := net.Pipe()
	defer b.Close()
	go func() {
		defer a.Close()
		io.WriteString(a, `{"prompt":"test","shape":"square","gemini":true}`+"\n")
	}()
	var legacy struct {
		Prompt string `json:"prompt"`
		Shape  string `json:"shape"`
	}
	if receive(b, &legacy) {
		t.Fatal("old client could bill an OpenAI account for a Gemini request")
	}
}
