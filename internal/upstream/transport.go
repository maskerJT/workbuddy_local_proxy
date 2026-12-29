// Package upstream defines the fixed OpenAI and Google connection policies.
package upstream

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

const BaseURL = "https://api.openai.com"

var errProxyRejected = errors.New("local proxy rejected CONNECT")

// Transport uses the system network route unless the user specifies a local HTTP proxy.
func Transport(port int) *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.Proxy = nil
	t.ResponseHeaderTimeout = 5 * time.Minute
	if port != 0 {
		t.Proxy = http.ProxyURL(&url.URL{Scheme: "http", Host: net.JoinHostPort("127.0.0.1", strconv.Itoa(port))})
		t.OnProxyConnectResponse = func(_ context.Context, _ *url.URL, _ *http.Request, r *http.Response) error {
			if r.StatusCode != http.StatusOK {
				return errProxyRejected
			}
			return nil
		}
	}
	return t
}
