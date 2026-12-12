package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/url"
	"os"
	"runtime"
	"syscall"
	"testing"
)

func TestNetworkIssue(t *testing.T) {
	socket := func(code syscall.Errno) error {
		return &net.OpError{Op: "dial", Net: "tcp", Err: os.NewSyscallError("connect", code)}
	}
	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{"dns", &net.DNSError{IsNotFound: true}, "network_dns"},
		{"dns-timeout", &net.DNSError{IsTimeout: true}, "network_dns"},
		{"deadline", context.DeadlineExceeded, "network_timeout"},
		{"read-timeout", os.ErrDeadlineExceeded, "network_timeout"},
		{"certificate", &tls.CertificateVerificationError{Err: errors.New("fixture")}, "network_tls"},
		{"untrusted", x509.UnknownAuthorityError{}, "network_tls"},
		{"hostname", x509.HostnameError{}, "network_tls"},
		{"invalid-chain", x509.CertificateInvalidError{}, "network_tls"},
		{"bad-record", tls.RecordHeaderError{}, "network_tls"},
		{"refused", socket(syscall.ECONNREFUSED), "network_refused"},
		{"reset", socket(syscall.ECONNRESET), "network_reset"},
		{"eof", io.ErrUnexpectedEOF, "network_reset"},
		{"canceled", context.Canceled, "network_canceled"},
		{"wsa-dns", socket(11001), "network_dns"},
		{"wsa-timeout", socket(10060), "network_timeout"},
		{"wsa-refused", socket(10061), "network_refused"},
		{"wsa-reset", socket(10054), "network_reset"},
		{"wsa-abort", socket(10053), "network_reset"},
		{"unknown", errors.New("sensitive diagnostic"), "network"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			wrapped := &url.Error{Op: "Post", URL: "https://private.invalid/?secret=fixture", Err: tc.err}
			if got := networkIssue(wrapped); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
	if runtime.GOOS == "windows" {
		if networkIssue(socket(64)) != "network_reset" || networkIssue(socket(995)) != "network_canceled" {
			t.Fatal("Windows overlapped I/O error classification")
		}
	}
}
