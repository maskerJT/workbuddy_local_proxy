//go:build !windows

package images

import (
	"context"
	"errors"
	"os"
)

type confirmationKey string

const userConfirmation confirmationKey = ""

func (confirmationKey) read() (bool, error) { return false, nil }
func (confirmationKey) write(always bool) error {
	if always {
		return errors.ErrUnsupported
	}
	return nil
}

func copyImageConfig(string) bool                  { return false }
func confirmImage(context.Context, imageArgs) bool { return false }

// Link a complete file without overwriting a pre-existing destination.
// The caller always removes the temporary name.
func publishImage(temp, name string) error {
	return os.Link(temp, name)
}
