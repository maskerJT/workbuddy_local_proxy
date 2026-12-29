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
	data, err := readPrivatePreference(string(key), len(confirmationValue))
	if err != nil || data == nil {
		return false, err
	}
	if string(data) != confirmationValue {
		return false, errors.New("生图确认偏好格式无效。")
	}
	return true, nil
}

func (key confirmationKey) write(always bool) error {
	if !always {
		return writePrivatePreference(string(key), nil)
	}
	return writePrivatePreference(string(key), []byte(confirmationValue))
}

// Only a missing file or directory returns (nil, nil). Empty, malformed or
// unsafe records must never be mistaken for a preference that was not set.
func readPrivatePreference(name string, limit int) ([]byte, error) {
	dir, err := openConfirmationDir(false)
	if err != nil || dir < 0 {
		return nil, err
	}
	defer unix.Close(dir)
	fd, err := unix.Openat(dir, name, unix.O_RDONLY|unix.O_CLOEXEC|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if err == unix.ENOENT {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(fd), name)
	defer f.Close()
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil || !validConfirmationFile(&st) {
		return nil, os.ErrPermission
	}
	data, err := io.ReadAll(io.LimitReader(f, int64(limit+1)))
	if err != nil {
		return nil, err
	}
	if len(data) == 0 || len(data) > limit {
		return nil, os.ErrInvalid
	}
	return data, nil
}

// An empty preference revokes the corresponding opt-in.
func writePrivatePreference(name string, data []byte) error {
	dir, err := openConfirmationDir(len(data) != 0)
	if err != nil || dir < 0 {
		return err
	}
	defer unix.Close(dir)
	var st unix.Stat_t
	err = unix.Fstatat(dir, name, &st, unix.AT_SYMLINK_NOFOLLOW)
	if err != nil && err != unix.ENOENT {
		return err
	}
	if err == nil && !validConfirmationFile(&st) {
		return os.ErrPermission
	}
	if len(data) == 0 {
		if err == unix.ENOENT {
			return nil
		}
		return unix.Unlinkat(dir, name, 0)
	}

	// Publish only a complete, private, opt-in record.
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
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return unix.Renameat(dir, tmp, dir, name)
}
