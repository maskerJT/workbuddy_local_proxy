//go:build !windows && !darwin

package images

import "errors"

type confirmationKey string

const userConfirmation confirmationKey = ""

func (confirmationKey) read() (bool, error) { return false, nil }
func (confirmationKey) write(always bool) error {
	if always {
		return errors.ErrUnsupported
	}
	return nil
}
