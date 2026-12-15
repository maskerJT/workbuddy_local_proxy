package update

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

// macOS tags are never made GitHub's Latest release. Older Windows clients
// and /releases/latest/download URLs must continue to see Windows assets.
func CheckMac(ctx context.Context, current, arch string) (*Release, error) {
	return checkMac(ctx, current, arch, transport())
}

func macPage(n int) string {
	return "https://api.github.com/repos/" + repo + "/releases?per_page=30&page=" + strconv.Itoa(n)
}

func checkMac(ctx context.Context, current, arch string, tr http.RoundTripper) (*Release, error) {
	local := parseVersion(current)
	if local == nil || (&Release{mac: true, arch: arch}).asset() == "" {
		return nil, ErrRelease
	}
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	var best []uint64
	var newest releaseMetadata
	for page := 1; ; page++ {
		if page > 10 {
			return nil, ErrRelease
		}
		resp, err := get(ctx, tr, macPage(page), 20*time.Second)
		if err != nil {
			return nil, err
		}
		data, err := io.ReadAll(io.LimitReader(resp.Body, maxMetadata+1))
		resp.Body.Close()
		if err != nil {
			return nil, requestError(err)
		}
		var releases []releaseMetadata
		if len(data) > maxMetadata || json.Unmarshal(data, &releases) != nil || len(releases) > 30 {
			return nil, ErrRelease
		}
		for _, m := range releases {
			tag, ok := strings.CutPrefix(m.Tag, "macos-")
			if !ok || !m.stable() {
				continue
			}
			v := parseVersion(tag)
			if v != nil && slices.Compare(v, best) > 0 {
				best, newest = v, m
			}
		}
		// Reconstruct page URLs locally. Never follow a URL from a response header.
		if !strings.Contains(resp.Header.Get("Link"), `rel="next"`) {
			break
		}
	}
	if best == nil {
		return nil, ErrRelease
	}
	if slices.Compare(best, local) <= 0 {
		return nil, nil
	}
	return newest.selectAsset(strings.TrimPrefix(newest.Tag, "macos-"), arch, true)
}
