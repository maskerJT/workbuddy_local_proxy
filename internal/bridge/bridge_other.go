//go:build !windows

package bridge

import (
	"context"
	"io"
)

func Listen(context.Context, generator) (io.Closer, error)     { return nil, ErrOffline }
func Generate(context.Context, string, string) (string, error) { return "", ErrOffline }
