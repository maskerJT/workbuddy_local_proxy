package images

import (
	"errors"

	"golang.org/x/sys/windows/registry"
)

type confirmationKey string

const (
	userConfirmation confirmationKey = `Software\WorkBuddyLocalProxy`
	skipValue                        = "SkipOpenAIAndGeminiConfirmation"
)

func (path confirmationKey) read() (bool, error) {
	key, err := registry.OpenKey(registry.CURRENT_USER, string(path), registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer key.Close()
	var data [4]byte
	n, kind, err := key.GetValue(skipValue, data[:])
	if errors.Is(err, registry.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	// Accept exactly REG_DWORD 1. Do not interpret arbitrary nonzero values,
	// truncated records, other data types or text as consent.
	if kind != registry.DWORD || n != len(data) || data != [4]byte{1} {
		return false, registry.ErrUnexpectedType
	}
	return true, nil
}

func (path confirmationKey) write(always bool) error {
	if always {
		key, _, err := registry.CreateKey(registry.CURRENT_USER, string(path), registry.SET_VALUE)
		if err != nil {
			return err
		}
		defer key.Close()
		return key.SetDWordValue(skipValue, 1)
	}
	key, err := registry.OpenKey(registry.CURRENT_USER, string(path), registry.SET_VALUE)
	if err == nil {
		defer key.Close()
		err = key.DeleteValue(skipValue)
	}
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	return err
}
