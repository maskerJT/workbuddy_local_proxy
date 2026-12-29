//go:build !windows

package images

import (
	"context"
	"os"
)

func copyImageConfig(string) bool { return false }

var ConfirmDesktop func(context.Context, string, string) bool

func confirmImage(ctx context.Context, a imageArgs) bool {
	return ConfirmDesktop != nil && ConfirmDesktop(ctx, a.Prompt, a.details())
}

// Link a complete file without overwriting a pre-existing destination.
// The caller always removes the temporary name.
func publishImage(temp, name string) error {
	return os.Link(temp, name)
}
