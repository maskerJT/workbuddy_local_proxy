//go:build !windows

package images

import "errors"

var errImageCredentialsUnavailable = errors.New("生图凭据管理和隐藏输入仅支持 Windows")

func readImageCredential() (string, error) { return "", errImageCredentialsUnavailable }
func saveImageCredential(string) error     { return errImageCredentialsUnavailable }
func deleteImageCredential() error         { return errImageCredentialsUnavailable }
func readHiddenKey() (string, error)       { return "", errImageCredentialsUnavailable }
