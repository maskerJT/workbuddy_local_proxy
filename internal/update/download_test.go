package update

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

type stub func(*http.Request) *http.Response

func (fn stub) RoundTrip(q *http.Request) (*http.Response, error) {
	return fn(q), nil
}

func reply(code int, body string) *http.Response {
	return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body)), ContentLength: int64(len(body)), Header: make(http.Header)}
}

func TestStableRelease(t *testing.T) {
	for _, arch := range []string{"amd64", "arm64"} {
		const tag = "v0.10.0"
		filename := assetName(arch)
		expected := assetBase + tag + "/" + filename
		payload := "test data"
		asset := fmt.Sprintf(`{"name":%q,"browser_download_url":%q,"state":"uploaded","size":%d,"digest":"sha256:%x"}`, filename, expected, len(payload), sha256.Sum256([]byte(payload)))
		meta := `{"tag_name":"v0.10.0","draft":false,"prerelease":false,"assets":[` + asset + `]}`
		tr := stub(func(q *http.Request) *http.Response {
			if q.Method != "GET" || q.Header.Get("Authorization") != "" || q.Header.Get("Cookie") != "" {
				t.Fatal("unexpected request")
			}
			switch q.URL.String() {
			case latestAPI:
				return reply(200, meta)
			case expected:
				resp := reply(302, "")
				resp.Header.Set("Location", "https://release-assets.githubusercontent.com/example")
				return resp
			case "https://release-assets.githubusercontent.com/example":
				return reply(200, payload)
			}
			t.Fatal("unexpected origin")
			return nil
		})
		for _, local := range []string{"v0.10.0", "v1.0.0", "v0.10.1"} {
			if r, err := check(t.Context(), local, arch, tr); r != nil || err != nil {
				t.Fatal("offered downgrade or same release", local)
			}
		}
		r, err := check(t.Context(), "v0.9.99", arch, tr)
		if err != nil || r == nil || r.Version != tag {
			t.Fatal("numeric comparison failed", err)
		}
		var b bytes.Buffer
		if err := r.download(t.Context(), &b, tr); err != nil || b.String() != payload {
			t.Fatal("bad verified download", err)
		}
		for _, invalid := range []string{
			"{}", strings.Replace(meta, asset, "", 1), strings.Replace(meta, asset, asset+","+asset, 1),
			strings.Replace(meta, "false", "true", 1), strings.Replace(meta, "prerelease\":false", "prerelease\":true", 1),
			strings.ReplaceAll(meta, tag, "v0.10.0-beta"), strings.ReplaceAll(meta, tag, "v01.0.0"),
			strings.ReplaceAll(meta, tag, "v2.4.1/../../"), strings.Replace(meta, "sha256:", "", 1),
			strings.ReplaceAll(meta, "github.com", "github.example"), strings.Replace(meta, "uploaded", "pending", 1),
		} {
			if r, err := check(t.Context(), "v0.9.0", arch, stub(func(*http.Request) *http.Response { return reply(200, invalid) })); r != nil || !errors.Is(err, ErrRelease) {
				t.Fatal("unsafe metadata accepted", invalid, err)
			}
		}
	}
}

func TestBadDownload(t *testing.T) {
	r := Release{Version: "v1.0.0", arch: "amd64", Size: 4, SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte("safe")))}
	for _, body := range []string{"fake", "short", "x", "safe with more"} {
		err := r.download(t.Context(), io.Discard, stub(func(*http.Request) *http.Response { resp := reply(200, body); resp.ContentLength = -1; return resp }))
		if !errors.Is(err, ErrIntegrity) {
			t.Fatal("accepted corrupted bytes", err)
		}
	}
	for _, target := range []string{"http://release-assets.githubusercontent.com/x", "https://github.com.example/file", "https://name@objects.githubusercontent.com/x", "https://release-assets.githubusercontent.com:80/"} {
		err := r.download(t.Context(), io.Discard, stub(func(q *http.Request) *http.Response {
			if q.URL.String() != r.url() {
				t.Fatal("untrusted redirect followed")
			}
			res := reply(302, "")
			res.Header.Set("Location", target)
			return res
		}))
		if !errors.Is(err, ErrIntegrity) {
			t.Fatal(target, err)
		}
	}
	for code, want := range map[int]error{429: ErrRateLimited, 404: ErrRelease, 502: ErrNetwork} {
		_, err := check(t.Context(), "v0.4.1", r.arch, stub(func(*http.Request) *http.Response { return reply(code, "") }))
		if !errors.Is(err, want) {
			t.Fatal(code, err)
		}
	}
}
