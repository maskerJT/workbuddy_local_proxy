//go:build !windows && !darwin

package images

import "errors"

const userBindingStore bindingStore = ""

func (bindingStore) read() ([]byte, error) { return nil, nil }
func (bindingStore) write(data []byte) error {
	if len(data) > 0 {
		return errors.ErrUnsupported
	}
	return nil
}
