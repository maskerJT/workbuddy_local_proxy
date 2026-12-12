//go:build !windows

package main

import "context"

func copyImageConfig(string) bool                  { return false }
func confirmImage(context.Context, imageArgs) bool { return false }
