package main

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"syscall"
	"time"

	"golang.org/x/sys/windows"

	"workbuddy_local_proxy/internal/images"
)

// Probe only this executable, never a command from a user's connector JSON.
// Use a clean child environment so that no API key is inherited.
func checkImageMCP(ctx context.Context) error {
	self, err := os.Executable()
	if err != nil {
		return errors.New("无法定位代理程序，请重新打开应用。")
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	return images.CheckMCP(func(input io.Reader, output io.Writer) error {
		cmd := exec.CommandContext(ctx, self, "-image-mcp")
		cmd.Env = []string{images.ProbeEnv + "=1"}
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
		cmd.WaitDelay = time.Second
		cmd.Stdin = input
		cmd.Stdout = &probeOutput{writer: output, remaining: 64 << 10}
		if err := cmd.Run(); err != nil {
			if ctx.Err() != nil {
				return errors.New("MCP 自检超时或已取消，请稍后重试。")
			}
			return errors.New("MCP 子进程运行失败，请检查本机运行权限。")
		}
		return nil
	})
}

type probeOutput struct {
	writer    io.Writer
	remaining int
}

func (out *probeOutput) Write(p []byte) (int, error) {
	if len(p) > out.remaining {
		return 0, io.ErrShortWrite
	}
	out.remaining -= len(p)
	return out.writer.Write(p)
}
