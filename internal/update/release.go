// Package update checks the project's public GitHub releases on user request.
package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	repo        = "maskerJT/workbuddy_local_proxy"
	latestAPI   = "https://api.github.com/repos/" + repo + "/releases/latest"
	assetBase   = "https://github.com/" + repo + "/releases/download/"
	maxMetadata = 1 << 20
	maxBinary   = 64 << 20
)

// Never return HTTP response text, signed CDN URLs or local paths to the UI.
var (
	ErrRateLimited = errors.New("GitHub request limited")
	ErrNetwork     = errors.New("GitHub request failed")
	ErrRelease     = errors.New("invalid or missing GitHub release")
	ErrIntegrity   = errors.New("unsafe redirect or invalid release download")
	ErrWrite       = errors.New("cannot write staged update")
)

// Release describes one architecture-specific asset pinned by the check.
type Release struct {
	Version string
	Size    int64
	SHA256  string
	arch    string
	mac     bool
}

func assetName(arch string) string {
	switch arch {
	case "amd64":
		return "WorkBuddy-Proxy-x64.exe"
	case "arm64":
		return "WorkBuddy-Proxy-arm64.exe"
	}
	return ""
}

func (r *Release) asset() string {
	if !r.mac {
		return assetName(r.arch)
	}
	switch r.arch {
	case "amd64":
		return "WorkBuddy-Proxy-macOS-x64.zip"
	case "arm64":
		return "WorkBuddy-Proxy-macOS-arm64.zip"
	}
	return ""
}

// Only canonical, stable vMAJOR.MINOR.PATCH tags may form part of a URL.
func parseVersion(tag string) []uint64 {
	if !strings.HasPrefix(tag, "v") || len(tag) > 33 {
		return nil
	}
	parts := strings.Split(tag[1:], ".")
	if len(parts) != 3 {
		return nil
	}
	var v [3]uint64
	for i, s := range parts {
		n, err := strconv.ParseUint(s, 10, 32)
		if err != nil || strconv.FormatUint(n, 10) != s {
			return nil
		}
		v[i] = n
	}
	return v[:]
}

func (r *Release) valid() bool {
	if r == nil || parseVersion(r.Version) == nil || r.asset() == "" || r.Size <= 0 || r.Size > maxBinary || len(r.SHA256) != sha256.Size*2 {
		return false
	}
	_, err := hex.DecodeString(r.SHA256)
	return err == nil && strings.ToLower(r.SHA256) == r.SHA256
}

func (r *Release) url() string {
	tag := r.Version
	if r.mac {
		tag = "macos-" + tag
	}
	return assetBase + tag + "/" + r.asset()
}

// Check returns nil, nil for an equal or older stable release. arch is runtime.GOARCH.
func Check(ctx context.Context, current, arch string) (*Release, error) {
	return check(ctx, current, arch, transport())
}

type releaseMetadata struct {
	Tag               string `json:"tag_name"`
	Draft, Prerelease *bool
	Assets            []struct {
		Name, State, Digest string
		Size                int64
		URL                 string `json:"browser_download_url"`
	}
}

func (m releaseMetadata) stable() bool {
	return m.Draft != nil && !*m.Draft && m.Prerelease != nil && !*m.Prerelease
}

// The existing Windows channel tracks only the repository's Latest release.
func check(ctx context.Context, current, arch string, tr http.RoundTripper) (*Release, error) {
	local := parseVersion(current)
	name := assetName(arch)
	if local == nil || name == "" {
		return nil, ErrRelease
	}
	resp, err := get(ctx, tr, latestAPI, 20*time.Second)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxMetadata+1))
	if err != nil {
		return nil, requestError(err)
	}
	var meta releaseMetadata
	if len(body) > maxMetadata || json.Unmarshal(body, &meta) != nil || !meta.stable() {
		return nil, ErrRelease
	}
	remote := parseVersion(meta.Tag)
	if remote == nil {
		return nil, ErrRelease
	}
	if slices.Compare(remote, local) <= 0 {
		return nil, nil
	}
	return meta.selectAsset(meta.Tag, arch, false)
}

func (meta releaseMetadata) selectAsset(version, arch string, mac bool) (*Release, error) {
	name := (&Release{arch: arch, mac: mac}).asset()
	var found *Release
	for _, a := range meta.Assets {
		if a.Name != name {
			continue
		}
		digest, ok := strings.CutPrefix(a.Digest, "sha256:")
		r := &Release{Version: version, Size: a.Size, SHA256: digest, arch: arch, mac: mac}
		if found != nil || !ok || a.State != "uploaded" || !r.valid() || a.URL != r.url() {
			return nil, ErrRelease
		}
		found = r
	}
	if found == nil {
		return nil, ErrRelease
	}
	return found, nil
}

// Download writes to a private staging writer. Callers must discard the
// staged bytes on ANY error. The digest comes from the same check the user saw.
func (r *Release) Download(ctx context.Context, dst io.Writer) error {
	return r.download(ctx, dst, transport())
}

func (r *Release) download(ctx context.Context, dst io.Writer, tr http.RoundTripper) error {
	if !r.valid() {
		return ErrRelease
	}
	resp, err := get(ctx, tr, r.url(), 3*time.Minute)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.ContentLength >= 0 && resp.ContentLength != r.Size {
		return ErrIntegrity
	}
	hash := sha256.New()
	written, err := io.Copy(io.MultiWriter(stageWriter{dst}, hash), io.LimitReader(resp.Body, r.Size+1))
	if err != nil {
		return requestError(err)
	}
	if written != r.Size || hex.EncodeToString(hash.Sum(nil)) != r.SHA256 {
		return ErrIntegrity
	}
	return ctx.Err()
}

type stageWriter struct{ io.Writer }

func (w stageWriter) Write(b []byte) (int, error) {
	n, err := w.Writer.Write(b)
	if err != nil || n != len(b) {
		return n, ErrWrite
	}
	return n, nil
}

// Keep update traffic separate from the model client, credentials, cookies,
// and environment-specified proxies. No connections persist between actions.
func transport() http.RoundTripper {
	return &http.Transport{
		DisableCompression:     true,
		DisableKeepAlives:      true,
		ResponseHeaderTimeout:  15 * time.Second,
		TLSHandshakeTimeout:    10 * time.Second,
		MaxResponseHeaderBytes: 128 << 10,
	}
}

func get(ctx context.Context, tr http.RoundTripper, address string, timeout time.Duration) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, ErrRelease
	}
	req.Header.Set("User-Agent", "WorkBuddy-Local-Proxy")
	isAPI := strings.HasPrefix(address, "https://api.github.com/")
	if isAPI {
		req.Header.Set("Accept", "application/vnd.github+json")
	}
	client := http.Client{Transport: tr, Timeout: timeout, CheckRedirect: func(next *http.Request, via []*http.Request) error {
		// The API must answer directly. A versioned asset may redirect once
		// to a GitHub release CDN, never to an arbitrary user-controlled host.
		u := next.URL
		if isAPI || len(via) != 1 || u.Scheme != "https" || u.User != nil ||
			(u.Host != "release-assets.githubusercontent.com" && u.Host != "objects.githubusercontent.com") {
			return ErrIntegrity
		}
		next.Header.Del("Referer")
		return nil
	}}
	res, err := client.Do(req)
	if err != nil {
		return nil, requestError(err)
	}
	if res.StatusCode == http.StatusOK {
		return res, nil
	}
	res.Body.Close()
	switch res.StatusCode {
	case http.StatusForbidden, http.StatusTooManyRequests:
		return nil, ErrRateLimited
	case http.StatusNotFound:
		return nil, ErrRelease
	}
	return nil, ErrNetwork
}

func requestError(err error) error {
	switch {
	case errors.Is(err, context.Canceled):
		return context.Canceled
	case errors.Is(err, ErrIntegrity), errors.Is(err, io.ErrUnexpectedEOF):
		return ErrIntegrity
	case errors.Is(err, ErrWrite):
		return ErrWrite
	default:
		return ErrNetwork
	}
}
