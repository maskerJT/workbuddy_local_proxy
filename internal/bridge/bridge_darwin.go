//go:build darwin && cgo

package bridge

/*
#include <libproc.h>
#include <sys/socket.h>
#include <sys/un.h>
#include <unistd.h>
static int localImagePeer(int fd, char *path) {
    uid_t uid; gid_t gid; pid_t pid = -1;
    socklen_t n=sizeof(pid);
    if (getpeereid(fd,&uid,&gid) || uid != geteuid()) return 0;
    if (getsockopt(fd,SOL_LOCAL,LOCAL_PEERPID,&pid,&n) || n!=sizeof(pid) || pid<=0) return 0;
    return proc_pidpath(pid,path,PROC_PIDPATHINFO_MAXSIZE);
}
*/
import "C"

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"
)

func trusted(c *net.UnixConn) bool {
	raw, err := c.SyscallConn()
	if err != nil {
		return false
	}
	var name [C.PROC_PIDPATHINFO_MAXSIZE]C.char
	var length C.int
	if raw.Control(func(fd uintptr) { length = C.localImagePeer(C.int(fd), &name[0]) }) != nil || length <= 0 || int(length) >= len(name) {
		return false
	}
	path := C.GoStringN(&name[0], length)
	self, err := os.Executable()
	if err != nil || !filepath.IsAbs(path) || filepath.Base(path) != filepath.Base(self) {
		return false
	}
	a, ea := os.Stat(path)
	b, eb := os.Stat(self)
	return ea == nil && eb == nil && os.SameFile(a, b)
}

func macOwned(fi os.FileInfo) bool {
	stat, ok := fi.Sys().(*syscall.Stat_t)
	return ok && stat.Uid == uint32(os.Geteuid())
}

func macEndpoint(create bool) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil || !filepath.IsAbs(home) {
		return "", errPeer
	}
	dir := filepath.Join(home, ".wbproxy-mac")
	if create {
		if err := os.Mkdir(dir, 0700); err != nil && !os.IsExist(err) {
			return "", errPeer
		}
	}
	info, err := os.Lstat(dir)
	if os.IsNotExist(err) {
		return "", ErrOffline
	}
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0700 || !macOwned(info) {
		return "", errPeer
	}
	path := filepath.Join(dir, "bridge.sock")
	if len(path) >= 104 {
		return "", errPeer
	}
	return path, nil
}

type macServer struct {
	once   sync.Once
	cancel context.CancelFunc
	ln     *net.UnixListener
	lock   *os.File
}

func (s *macServer) Close() error {
	s.once.Do(func() { s.cancel(); s.ln.Close(); s.lock.Close() })
	return nil
}

func Listen(ctx context.Context, generate generator) (io.Closer, error) {
	if generate == nil || ctx.Err() != nil {
		return nil, errPeer
	}
	path, err := macEndpoint(true)
	if err != nil {
		return nil, err
	}
	lock, err := os.OpenFile(filepath.Join(filepath.Dir(path), "listener.lock"), os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0600)
	if err != nil {
		return nil, errPeer
	}
	claimed := false
	defer func() {
		if !claimed {
			lock.Close()
		}
	}()
	info, err := lock.Stat()
	if err != nil || !info.Mode().IsRegular() || !macOwned(info) || info.Mode().Perm() != 0600 || syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		return nil, errPeer
	}
	// Only reclaim this user's stale socket after obtaining the lifetime lock.
	if old, e := os.Lstat(path); e == nil {
		if old.Mode()&os.ModeSocket == 0 || !macOwned(old) {
			return nil, errPeer
		}
		live, e := net.DialTimeout("unix", path, 300*time.Millisecond)
		if e == nil {
			live.Close()
			return nil, errPeer
		}
		if !errors.Is(e, syscall.ECONNREFUSED) || os.Remove(path) != nil {
			return nil, errPeer
		}
	} else if !os.IsNotExist(e) {
		return nil, errPeer
	}
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return nil, err
	}
	ln.SetUnlinkOnClose(true)
	if os.Chmod(path, 0600) != nil {
		ln.Close()
		return nil, errPeer
	}
	job, cancel := context.WithCancel(ctx)
	s := &macServer{cancel: cancel, ln: ln, lock: lock}
	claimed = true
	context.AfterFunc(job, func() { s.Close() })
	go func() {
		defer s.Close()
		slots := make(chan struct{}, 1)
		for {
			c, e := ln.AcceptUnix()
			if e != nil {
				return
			}
			if !trusted(c) {
				c.Close()
				continue
			}
			select {
			case slots <- struct{}{}:
				go func() { defer func() { <-slots }(); handle(job, c, generate) }()
			default:
				c.Close()
			}
		}
	}()
	return s, nil
}

func Generate(ctx context.Context, prompt, shape string, gemini bool) (string, error) {
	path, err := macEndpoint(false)
	if err != nil {
		return "", err
	}
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return "", ErrOffline
	}
	if err != nil || info.Mode()&os.ModeSocket == 0 || info.Mode().Perm() != 0600 || !macOwned(info) {
		return "", errPeer
	}
	d := net.Dialer{Timeout: 3 * time.Second}
	conn, err := d.DialContext(ctx, "unix", path)
	if errors.Is(err, syscall.ENOENT) || errors.Is(err, syscall.ECONNREFUSED) {
		return "", ErrOffline
	}
	if err != nil {
		return "", errPeer
	}
	c, ok := conn.(*net.UnixConn)
	if !ok || !trusted(c) {
		conn.Close()
		return "", errPeer
	}
	return exchange(ctx, c, request{Prompt: prompt, Shape: shape, Gemini: gemini})
}
