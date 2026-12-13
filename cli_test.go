package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"workbuddy_local_proxy/internal/buildinfo"
)

func TestCommandDefaultsAndAliases(t *testing.T) {
	for _, tc := range []struct{ program, command string }{
		{"workbuddy-local-proxy.exe", "start"}, {"wbproxy", "help"}, {"bin/WBPROXY.EXE", "help"},
	} {
		got, err := parseCommand(tc.program, nil)
		if err != nil || got.command != tc.command || got.host() != "127.0.0.1:8765" {
			t.Fatal(tc, got, err)
		}
	}
	for _, cmd := range commands {
		native, err := parseCommand("wbproxy", []string{cmd.name})
		if err != nil || native.command != cmd.name {
			t.Fatal(cmd.name, err)
		}
		if cmd.legacy == "" {
			continue
		}
		for _, prefix := range []string{"-", "--"} {
			old, err := parseCommand("workbuddy-local-proxy.exe", []string{prefix + cmd.legacy})
			if err != nil || old != native {
				t.Fatal(cmd.legacy, old, native, err)
			}
		}
	}
}

func TestCommandOptions(t *testing.T) {
	for input, want := range map[string]options{
		"start --port 18765 --no-browser --proxy-port 6789": {"start", 18765, 6789, true},
		"-no-browser -port 18765 -proxy-port 6789":          {"start", 18765, 6789, true},
		"STATUS --port 18765":                               {"status", 18765, 0, false},
		"images --proxy-port 7890":                          {"images", 8765, 7890, false},
		"-proxy-port 7890 -setup-images":                    {"images", 8765, 7890, false},
		"-image-mcp -proxy-port 7890":                       {"mcp", 8765, 7890, false},
	} {
		got, err := parseCommand("wbproxy", strings.Fields(input))
		if err != nil || got != want {
			t.Errorf("%q: %+v %v", input, got, err)
		}
	}
}

func TestBadInputDoesNotStartProxy(t *testing.T) {
	for _, arg := range []string{"typo", "images secret", "-image-mcp -version", "-image-config -no-browser", "-check -setup-images",
		"version --proxy-port 1", "-port 0", "status --port 65536", "start --port 123 --proxy-port 123", "proxy --proxy-port 9000",
		"images --proxy-port -5", "--secret", "--port secret", "mcp -remove-images-key", "-image-mcp -- secret"} {
		if _, err := parseCommand("wbproxy", strings.Fields(arg)); err == nil || strings.Contains(err.Error(), "secret") {
			t.Errorf("%q unexpectedly accepted or leaked input", arg)
		}
	}
}

func TestOfflineCommandOutput(t *testing.T) {
	for _, name := range []string{"version", "check", "help", "image-config"} {
		t.Run(name, func(t *testing.T) {
			opts, err := parseCommand("wbproxy", []string{name})
			var out bytes.Buffer
			if err != nil || run(opts, &out) != nil {
				t.Fatal("command failed", err)
			}
			switch name {
			case "version":
				if out.String() != "WorkBuddy Local Proxy "+buildinfo.Version+"\n" {
					t.Fatal("installer version mismatch")
				}
			case "check":
				if !strings.Contains(out.String(), "MCP") {
					t.Fatal("missing image check")
				}
			case "help":
				for _, cmd := range commands {
					if !strings.Contains(out.String(), cmd.name) {
						t.Fatal("missing command", cmd.name)
					}
				}
			case "image-config":
				if !json.Valid(out.Bytes()) || !strings.Contains(out.String(), "-image-mcp") || strings.Contains(out.String(), "API_KEY") {
					t.Fatal("invalid MCP configuration")
				}
			}
		})
	}
}
