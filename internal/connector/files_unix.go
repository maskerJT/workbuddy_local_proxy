//go:build unix

package connector

import (
	"os"
	"syscall"
)

func linked(info os.FileInfo) bool { return info.Mode()&os.ModeSymlink != 0 }

func singleLink(_ *os.File, info os.FileInfo) bool {
	s, ok := info.Sys().(*syscall.Stat_t)
	return ok && s.Nlink == 1
}

func createTemp(root *os.Root, tmp string, original os.FileInfo) (*os.File, error) {
	f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil || original == nil {
		return f, err
	}
	if original.Mode().Perm()&0200 == 0 {
		err = os.ErrPermission
	} else {
		err = f.Chmod(original.Mode().Perm())
	}
	if err != nil {
		f.Close()
		root.Remove(tmp)
		return nil, err
	}
	return f, nil
}

func install(root *os.Root, tmp string, replace bool) bool {
	if !replace {
		return root.Link(tmp, file) == nil
	}
	return root.Rename(tmp, file) == nil
}
