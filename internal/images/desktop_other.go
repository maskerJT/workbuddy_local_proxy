//go:build !windows

package images

import (
	"context"
	"os"
)

func copyImageConfig(string) bool                  { return false }
func confirmImage(context.Context, imageArgs) bool { return false }

// Link a complete file without overwriting a pre-existing destination.
// The caller always removes the temporary name.
func publishImage(temp, name string) error {
	return os.Link(temp, name)
}
