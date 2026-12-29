package main

import (
	"context"
	"io"
	"os"
	"testing"

	"workbuddy_local_proxy/internal/images"
)

// Exercise the same CLI dispatch used by the shipped GUI child without
// compiling a second binary or invoking a client from the user's profile.
func TestMain(m *testing.M) {
	if len(os.Args) == 2 && os.Args[1] == "-image-mcp" {
		if os.Getenv(images.ProbeEnv) != "1" || os.Getenv("WB_TEST_PRIVATE") != "" {
			os.Exit(3)
		}
		desktopBuild = "1"
		main()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestCheckImageMCP(t *testing.T) {
	t.Setenv("WB_TEST_PRIVATE", "not-for-the-child")
	watch := images.WatchHandshakes(0)
	defer watch.Close()
	if err := checkImageMCP(t.Context()); err != nil {
		t.Fatal(err)
	}
	if images.Connected(0) || watch.Seen() {
		t.Fatal("probe reported a real client connection")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if checkImageMCP(ctx) == nil {
		t.Fatal("a canceled probe cannot pass")
	}
}

func TestProbeOutputBound(t *testing.T) {
	out := &probeOutput{writer: io.Discard, remaining: 5}
	if n, err := out.Write([]byte("123")); n != 3 || err != nil {
		t.Fatal("short response failed")
	}
	if n, err := out.Write([]byte("456")); n != 0 || err == nil {
		t.Fatal("accepted oversized response")
	}
}
