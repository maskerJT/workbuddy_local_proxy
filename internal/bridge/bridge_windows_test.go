package bridge

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Microsoft/go-winio"
)

func testEndpoint(t *testing.T) (endpoint, string) {
	e, err := localEndpoint()
	if err != nil {
		t.Fatal(err)
	}
	e.name += fmt.Sprintf("-test-%d-%s", os.Getpid(), t.Name())
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return e, filepath.Base(exe)
}

func TestWindowsPipe(t *testing.T) {
	ep, exe := testEndpoint(t)
	req := request{Prompt: "sample", Shape: "portrait"}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	if _, err := ep.generate(ctx, req, exe); !errors.Is(err, ErrOffline) {
		t.Fatal("missing pipe", err)
	}
	path := filepath.Join(t.TempDir(), "image.png")
	s, err := ep.listen(ctx, func(_ context.Context, prompt, shape string) (string, error) {
		if prompt != req.Prompt || shape != req.Shape {
			t.Error("wrong request")
		}
		return path, nil
	}, exe)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	got, err := ep.generate(ctx, req, exe)
	if got != path || err != nil {
		t.Fatal("pipe exchange", err)
	}
}

func TestWindowsImpostorGetsNoPrompt(t *testing.T) {
	ep, _ := testEndpoint(t)
	ln, err := winio.ListenPipe(ep.name, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	bytesRead := make(chan int, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			bytesRead <- 0
			return
		}
		defer c.Close()
		var buf [1]byte
		n, _ := c.Read(buf[:])
		bytesRead <- n
	}()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	_, err = ep.generate(ctx, request{Prompt: "sample"}, "not-this-process.exe")
	if !errors.Is(err, errPeer) {
		t.Fatal("accepted impostor", err)
	}
	ln.Close() // A rejected connection can disappear before Accept returns.
	if <-bytesRead != 0 {
		t.Fatal("sent data before validation")
	}
}

func TestWindowsBusyDoesNotQueueOrFallback(t *testing.T) {
	ep, exe := testEndpoint(t)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	running := make(chan struct{}, 1)
	s, err := ep.listen(ctx, func(job context.Context, _, _ string) (string, error) {
		select {
		case running <- struct{}{}:
		default:
		}
		<-job.Done()
		return "", job.Err()
	}, exe)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	req := request{Prompt: "sample", Shape: "portrait"}
	done := make(chan struct{})
	go func() {
		defer close(done)
		ep.generate(ctx, req, exe)
	}()
	select {
	case <-running:
	case <-ctx.Done():
		t.Fatal("first request never ran")
	}
	if _, err := ep.generate(ctx, req, exe); err == nil || errors.Is(err, ErrOffline) || ctx.Err() != nil {
		t.Fatal("concurrent request was not immediately rejected", err)
	}
	s.Close()
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("server did not cancel request")
	}
}
