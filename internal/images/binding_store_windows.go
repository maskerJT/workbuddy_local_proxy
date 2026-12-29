package images

import (
	"errors"

	"golang.org/x/sys/windows/registry"
)

const (
	userBindingStore = bindingStore(userConfirmation)
	bindingValue     = "ImageModelBindings"
)

func (s bindingStore) read() ([]byte, error) {
	key, err := registry.OpenKey(registry.CURRENT_USER, string(s), registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer key.Close()

	// Use a bounded buffer. Larger values fail with ERROR_MORE_DATA.
	var data [maxBindingData]byte
	n, kind, err := key.GetValue(bindingValue, data[:])
	if errors.Is(err, registry.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if kind != registry.BINARY || n <= 0 || n > len(data) {
		return nil, registry.ErrUnexpectedType
	}
	return data[:n], nil
}

func (s bindingStore) write(data []byte) error {
	if len(data) > 0 {
		key, _, err := registry.CreateKey(registry.CURRENT_USER, string(s), registry.SET_VALUE)
		if err != nil {
			return err
		}
		defer key.Close()
		return key.SetBinaryValue(bindingValue, data)
	}
	key, err := registry.OpenKey(registry.CURRENT_USER, string(s), registry.SET_VALUE)
	if err == nil {
		defer key.Close()
		err = key.DeleteValue(bindingValue)
	}
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	return err
}
