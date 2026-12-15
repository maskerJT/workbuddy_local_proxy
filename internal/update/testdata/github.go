// CI-only transport used with go build -overlay in scripts/test-desktop.ps1.
// Both endpoints come from the locally built, unmodified desktop application.
package update

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"runtime"
)

type githubFixture struct{}

func transport() http.RoundTripper { return githubFixture{} }

func (githubFixture) RoundTrip(req *http.Request) (*http.Response, error) {
	data, err := os.ReadFile(os.Getenv("TEST_DESKTOP_BUILD"))
	if err != nil {
		return nil, err
	}
	version := os.Getenv("TEST_DESKTOP_VERSION")
	r := Release{Version: version, arch: runtime.GOARCH}
	switch req.URL.String() {
	case latestAPI:
		data = []byte(fmt.Sprintf(`{"tag_name":%q,"draft":false,"prerelease":false,"assets":[{"name":%q,"size":%d,"state":"uploaded","digest":"sha256:%x","browser_download_url":%q}]}`, version, assetName(runtime.GOARCH), len(data), sha256.Sum256(data), r.url()))
	case r.url():
	default:
		return nil, errors.New("unexpected URL")
	}
	return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(data)), ContentLength: int64(len(data)), Request: req}, nil
}
