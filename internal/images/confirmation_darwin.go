package images

import (
	"crypto/rand"
	"errors"
	"io"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

type confirmationKey string

const (
	userConfirmation  confirmationKey = "skip-openai-and-gemini-confirmation"
	confirmationDir                   = ".wbproxy-mac"
	confirmationValue                 = "skip-openai-and-gemini-confirmation=1\n"
)

// Pin the private directory for all subsequent operations, including revocation.
// Neither a missing file nor a missing directory implies consent.
func openConfirmationDir(create bool) (int, error) {
	home, err := os.UserHomeDir()
	if err != nil || !filepath.IsAbs(home) {
		return -1, os.ErrInvalid
	}
	const flags = unix.O_RDONLY | unix.O_DIRECTORY | unix.O_NOFOLLOW | unix.O_CLOEXEC
	parent, err := unix.Open(home, flags, 0)
	if err != nil {
		return -1, err
	}
	defer unix.Close(parent)
	if create {
		if err := unix.Mkdirat(parent, confirmationDir, 0700); err != nil && err != unix.EEXIST {
			return -1, err
		}
	}
	dir, err := unix.Openat(parent, confirmationDir, flags, 0)
	if !create && err == unix.ENOENT {
		return -1, nil
	}
	if err != nil {
		return -1, err
	}
	var st unix.Stat_t
	if err := unix.Fstat(dir, &st); err != nil || st.Uid != uint32(os.Geteuid()) || st.Mode != unix.S_IFDIR|0700 {
		unix.Close(dir)
		return -1, os.ErrPermission
	}
	return dir, nil
}

func validConfirmationFile(st *unix.Stat_t) bool {
	return st.Mode == unix.S_IFREG|0600 && st.Uid == uint32(os.Geteuid()) && st.Nlink == 1
}

func (key confirmationKey) read() (bool, error) {
	dir, err := openConfirmationDir(false)
	if err != nil || dir < 0 {
		return false, err
	}
	defer unix.Close(dir)
	fd, err := unix.Openat(dir, string(key), unix.O_RDONLY|unix.O_CLOEXEC|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if err == unix.ENOENT {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	f := os.NewFile(uintptr(fd), string(key))
	defer f.Close()
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil || !validConfirmationFile(&st) {
		return false, os.ErrPermission
	}
	data, err := io.ReadAll(io.LimitReader(f, int64(len(confirmationValue)+1)))
	if err != nil {
		return false, err
	}
	if string(data) != confirmationValue {
		return false, errors.New("生图确认偏好格式无效。")
	}
	return true, nil
}

func (key confirmationKey) write(always bool) error {
	dir, err := openConfirmationDir(always)
	if err != nil || dir < 0 {
		return err
	}
	defer unix.Close(dir)
	var st unix.Stat_t
	err = unix.Fstatat(dir, string(key), &st, unix.AT_SYMLINK_NOFOLLOW)
	if err != nil && err != unix.ENOENT {
		return err
	}
	if err == nil && !validConfirmationFile(&st) {
		return os.ErrPermission
	}
	if !always {
		if err == unix.ENOENT {
			return nil
		}
		return unix.Unlinkat(dir, string(key), 0)
	}

	// Publish only a complete, private, fixed opt-in marker.
	tmp := ".confirmation-" + rand.Text()
	fd, err := unix.Openat(dir, tmp, unix.O_WRONLY|unix.O_CLOEXEC|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW, 0600)
	if err != nil {
		return err
	}
	defer unix.Unlinkat(dir, tmp, 0)
	f := os.NewFile(uintptr(fd), tmp)
	if err := unix.Fstat(fd, &st); err != nil || !validConfirmationFile(&st) {
		f.Close()
		return os.ErrPermission
	}
	if _, err := f.WriteString(confirmationValue); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return unix.Renameat(dir, tmp, dir, string(key))
}
