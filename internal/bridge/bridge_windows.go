package bridge

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Microsoft/go-winio"
	"golang.org/x/sys/windows"
)

const gui = "WorkBuddy Proxy.exe"

// AppName accepts only our installed filename and the two portable releases.
func AppName(base string) bool {
	return strings.EqualFold(base, gui) || strings.EqualFold(base, "WorkBuddy-Proxy-x64.exe") || strings.EqualFold(base, "WorkBuddy-Proxy-arm64.exe")
}

type endpoint struct{ name, sid, dir string }

func localEndpoint() (endpoint, error) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return endpoint{}, errPeer
	}
	exe, err := os.Executable()
	if err != nil {
		return endpoint{}, errPeer
	}
	dir := filepath.Dir(exe)
	sid := user.User.Sid.String()
	name := fmt.Sprintf(`\\.\pipe\workbuddy-images-v1-%s-%x`, sid, sha256.Sum256([]byte(strings.ToLower(dir))))
	return endpoint{name, sid, dir}, nil
}

type getPID func(windows.Handle, *uint32) error

// The pipe name and ACL alone do not protect a prompt against a local
// impostor. Verify the OS-reported process on both ends before sending data.
func (e endpoint) trusted(c net.Conn, pidFor getPID, allowed ...string) bool {
	pipe, ok := c.(interface{ Fd() uintptr })
	var pid uint32
	if !ok || pidFor(windows.Handle(pipe.Fd()), &pid) != nil {
		return false
	}
	proc, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(proc)
	var token windows.Token
	if windows.OpenProcessToken(proc, windows.TOKEN_QUERY, &token) != nil {
		return false
	}
	defer token.Close()
	user, err := token.GetTokenUser()
	if err != nil || user.User.Sid.String() != e.sid {
		return false
	}
	buf := make([]uint16, 32768)
	n := uint32(len(buf))
	if windows.QueryFullProcessImageName(proc, 0, &buf[0], &n) != nil {
		return false
	}
	actual := windows.UTF16ToString(buf[:n])
	for _, base := range allowed {
		wanted := filepath.Join(e.dir, base)
		if strings.EqualFold(actual, wanted) {
			a, errA := os.Stat(actual)
			b, errB := os.Stat(wanted)
			return errA == nil && errB == nil && os.SameFile(a, b)
		}
	}
	return false
}

type server struct {
	net.Listener
	cancel context.CancelFunc
}

func (s *server) Close() error { s.cancel(); return s.Listener.Close() }

func Listen(ctx context.Context, generate generator) (io.Closer, error) {
	ep, err := localEndpoint()
	if err != nil {
		return nil, err
	}
	exe, err := os.Executable()
	if err != nil || !AppName(filepath.Base(exe)) {
		return nil, errPeer
	}
	return ep.listen(ctx, generate, filepath.Base(exe), "workbuddy-local-proxy.exe", "wbproxy.exe")
}

func (e endpoint) listen(ctx context.Context, generate generator, clients ...string) (io.Closer, error) {
	// go-winio creates the first instance exclusively and rejects remote clients.
	ln, err := winio.ListenPipe(e.name, &winio.PipeConfig{
		SecurityDescriptor: "D:P(A;;GA;;;" + e.sid + ")",
		InputBufferSize:    64 << 10, OutputBufferSize: 64 << 10,
	})
	if err != nil {
		return nil, errPeer
	}
	ctx, cancel := context.WithCancel(ctx)
	context.AfterFunc(ctx, func() { ln.Close() })
	go func() {
		defer cancel()
		slot := make(chan struct{}, 1)
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			if !e.trusted(c, windows.GetNamedPipeClientProcessId, clients...) {
				c.Close()
				continue
			}
			select {
			case slot <- struct{}{}:
				go func() {
					defer func() { <-slot }()
					handle(ctx, c, generate)
				}()
			default:
				c.Close() // Never queue or retry a potentially billable request.
			}
		}
	}()
	return &server{ln, cancel}, nil
}

func Generate(ctx context.Context, prompt, shape string, gemini bool) (string, error) {
	ep, err := localEndpoint()
	if err != nil {
		return "", err
	}
	server := gui
	if exe, err := os.Executable(); err == nil && AppName(filepath.Base(exe)) {
		server = filepath.Base(exe)
	}
	return ep.generate(ctx, request{Prompt: prompt, Shape: shape, Gemini: gemini}, server)
}

func (e endpoint) generate(ctx context.Context, r request, serverName string) (string, error) {
	dial, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	c, err := winio.DialPipeContext(dial, e.name)
	if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) {
		return "", ErrOffline
	}
	if err != nil {
		return "", errPeer
	}
	if !e.trusted(c, windows.GetNamedPipeServerProcessId, serverName) {
		c.Close()
		return "", errPeer
	}
	return exchange(ctx, c, r)
}
