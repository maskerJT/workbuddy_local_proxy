package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http"
	"runtime"
	"syscall"
)

// Keep the diagnostic vocabulary closed. A transport error can contain a
// request URL, credentials or peer details, so never format it for the UI.
func networkIssue(err error) string {
	var dns *net.DNSError
	var timeout net.Error
	var verify *tls.CertificateVerificationError
	var record tls.RecordHeaderError
	var alert tls.AlertError
	var authority x509.UnknownAuthorityError
	var hostname x509.HostnameError
	var invalid x509.CertificateInvalidError
	var roots x509.SystemRootsError
	switch {
	case errors.Is(err, errProxyRejected):
		return "network_proxy"
	case errors.Is(err, context.Canceled):
		return "network_canceled"
	case errors.As(err, &dns):
		return "network_dns"
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &timeout) && timeout.Timeout():
		return "network_timeout"
	case errors.As(err, &verify), errors.As(err, &record), errors.As(err, &alert),
		errors.As(err, &authority), errors.As(err, &hostname), errors.As(err, &invalid),
		errors.As(err, &roots), errors.Is(err, http.ErrSchemeMismatch):
		return "network_tls"
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return "network_reset"
	}

	// Go's Windows syscall.ECONN* values are placeholders. Winsock uses the
	// original WSA codes, usually wrapped by net.OpError and os.SyscallError.
	var code syscall.Errno
	if errors.As(err, &code) {
		switch code {
		case syscall.ECONNREFUSED, 10061:
			return "network_refused"
		case syscall.ECONNRESET, syscall.ECONNABORTED, syscall.ENETRESET, syscall.EPIPE, 10052, 10053, 10054:
			return "network_reset"
		case syscall.ETIMEDOUT, 10060:
			return "network_timeout"
		case 11001, 11002, 11003, 11004:
			return "network_dns"
		}
		if runtime.GOOS == "windows" {
			switch code {
			case 64, 109: // ERROR_NETNAME_DELETED, ERROR_BROKEN_PIPE
				return "network_reset"
			case 995: // ERROR_OPERATION_ABORTED
				return "network_canceled"
			}
		}
	}
	return "network"
}
