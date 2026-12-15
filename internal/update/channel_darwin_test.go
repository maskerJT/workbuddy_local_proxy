package update

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func macMetadata(tag string) string {
	const name = "WorkBuddy-Proxy-macOS-arm64.zip"
	return fmt.Sprintf(`{"tag_name":%q,"draft":false,"prerelease":false,"assets":[{"name":%q,"browser_download_url":%q,"state":"uploaded","size":3,"digest":"sha256:%x"}]}`, tag, name, assetBase+tag+"/"+name, sha256.Sum256([]byte("zip")))
}

func TestMacChannelIsIndependent(t *testing.T) {
	fixture := stub(func(req *http.Request) *http.Response {
		if req.Method != "GET" || req.Header.Get("Authorization") != "" || req.Header.Get("Cookie") != "" || req.Header.Get("Accept") != "application/vnd.github+json" {
			t.Fatal("unexpected API request")
		}
		switch req.URL.String() {
		case macPage(1):
			body := []string{macMetadata("v9.1.0"), macMetadata("macos-v2.0.0-beta"), macMetadata("macos-v0.9.9"), strings.Replace(macMetadata("macos-v5.0.0"), "false", "true", 1), strings.Replace(macMetadata("macos-v4.0.0"), `"prerelease":false`, `"prerelease":true`, 1)}
			res := reply(200, "["+strings.Join(body, ",")+"]")
			res.Header.Set("Link", `<https://example.invalid/ignored>; rel="next"`)
			return res
		case macPage(2):
			return reply(200, "["+macMetadata("macos-v0.10.0")+"]")
		default:
			t.Fatal("unexpected URL", req.URL)
			return nil
		}
	})
	for _, version := range []string{"v0.9.8", "v0.10.0", "v1.0.0"} {
		r, err := checkMac(t.Context(), version, "arm64", fixture)
		if err != nil || (version == "v0.9.8") != (r != nil) || (r != nil && r.Version != "v0.10.0") {
			t.Fatalf("%s: %v %v", version, r, err)
		}
	}
}
func TestMacRejectsOtherPlatformsAndMalformedMetadata(t *testing.T) {
	good := macMetadata("macos-v2.0.0")
	for _, bad := range []string{
		macMetadata("v2.0.0"), macMetadata("macos-v02.0.0"),
		strings.ReplaceAll(good, "macOS-arm64.zip", "arm64.exe"),
		strings.ReplaceAll(good, "macOS-arm64.zip", "macOS-x64.zip"),
		strings.Replace(good, "/macos-v2.0.0/", "/v2.0.0/", 1),
		strings.Replace(good, "sha256:", "sha512:", 1),
		strings.Replace(good, "https://github.com", "https://example.invalid", 1),
		strings.Replace(good, "uploaded", "incomplete", 1),
	} {
		r, err := checkMac(t.Context(), "v1.0.0", "arm64", stub(func(*http.Request) *http.Response { return reply(200, "["+bad+"]") }))
		if r != nil || !errors.Is(err, ErrRelease) {
			t.Fatal("accepted unexpected asset")
		}
	}
	r, err := checkMac(t.Context(), "v1.0.0", "arm64", stub(func(*http.Request) *http.Response {
		res := reply(302, "")
		res.Header.Set("Location", "https://release-assets.githubusercontent.com/redirect")
		return res
	}))
	if r != nil || !errors.Is(err, ErrIntegrity) {
		t.Fatal("accepted metadata redirect")
	}
}
