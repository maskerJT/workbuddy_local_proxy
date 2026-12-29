//go:build !windows && (!darwin || !cgo)

package bridge

import (
	"context"
	"io"
)

func Listen(context.Context, generator) (io.Closer, error)           { return nil, ErrOffline }
func Generate(context.Context, string, string, bool) (string, error) { return "", ErrOffline }
