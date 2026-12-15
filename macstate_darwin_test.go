//go:build darwin && cgo

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"workbuddy_local_proxy/internal/chat"
	"workbuddy_local_proxy/internal/connector"
	"workbuddy_local_proxy/internal/images"
)

func TestMacStatusAndActions(t *testing.T) {
	s := chat.Status{Requests: 7, Patched: 6, LastStatus: 200}
	for _, tt := range []struct {
		state                connector.State
		live                 bool
		key                  images.Mode
		label, config, share string
	}{
		{connector.Ready, true, images.Shared, "已连接", "检查配置", "关闭复用"},
		{connector.Ready, false, images.Waiting, "已配置", "检查配置", "关闭复用"},
		{connector.Missing, false, images.Independent, "待接入", "接入生图", "开启复用"},
		{connector.Conflict, false, images.Changed, "核对配置", "检查配置", "开启复用"},
	} {
		v := dashboard(s, tt.state, tt.live, tt.key, images.AskEveryTime)
		if v.MCP != tt.label || v.ConfigAction != tt.config || v.ShareAction != tt.share || !v.Healthy || !strings.Contains(v.Summary, "HTTP 200") || v.Choice != images.AskEveryTime {
			t.Fatal(v)
		}
	}
	s.LastIssue = "network"
	s.LastStatus = 502
	d := dashboard(s, connector.Ready, false, images.Shared, images.SkipThisRun)
	if d.Healthy || !strings.Contains(d.Summary, "网络") || d.Choice != images.SkipThisRun {
		t.Fatal(d)
	}
}

func TestMacBothProfilesPreferRegisteredExecutable(t *testing.T) {
	home := t.TempDir()
	for _, dir := range []string{".workbuddy-ai", ".workbuddy"} {
		if err := os.Mkdir(filepath.Join(home, dir), 0700); err != nil {
			t.Fatal(err)
		}
	}
	exe := filepath.Join(home, "WorkBuddyProxy")
	if err := os.WriteFile(exe, []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	if connector.Standard.Register(home, exe, 0) != connector.Ready || macProfile(home, exe) != connector.Standard {
		t.Fatal("unexpected profile")
	}
}
