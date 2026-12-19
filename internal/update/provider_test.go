package update

import (
	"bytes"
	"crypto"
	"crypto/ed25519"
	"crypto/sha512"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/updater"
)

func TestUpdaterPublicKey(t *testing.T) {
	cfg, err := Config("0.0.0-dev", nil)
	if err != nil {
		t.Fatal(err)
	}
	block, rest := pem.Decode(cfg.PublicKey)
	if block == nil || block.Type != "PUBLIC KEY" || len(rest) != 0 {
		t.Fatal("expected one PUBLIC KEY PEM block")
	}
	key, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	publicKey, ok := key.(ed25519.PublicKey)
	if !ok || len(publicKey) != ed25519.PublicKeySize {
		t.Fatalf("expected a 32-byte Ed25519 public key, got %T", key)
	}
	const expected = "315b99555f33f02f497d7e4b56eff06ae03ae8482e3bc1b23b6ef60881639fe4"
	if got := hex.EncodeToString(publicKey); got != expected {
		t.Fatalf("public key = %s, want %s", got, expected)
	}
}

const testReleaseVersion = "2.0.0-beta.2"

type testUpdateManifest struct {
	SchemaVersion int                  `json:"schemaVersion"`
	Version       string               `json:"version"`
	Channel       string               `json:"channel"`
	Artifacts     []testUpdateArtifact `json:"artifacts"`
}
type testUpdateArtifact struct {
	Platform      string `json:"platform"`
	Arch          string `json:"arch,omitempty"`
	URL           string `json:"url"`
	Size          int64  `json:"size"`
	DigestAlgo    string `json:"digestAlgo"`
	Digest        string `json:"digest"`
	SignatureAlgo string `json:"signatureAlgo"`
	Signature     string `json:"signature"`
}

func signedTestArtifact(t *testing.T, priv ed25519.PrivateKey, artifact []byte, platform, arch string) testUpdateArtifact {
	t.Helper()
	digest := sha512.Sum512(artifact)
	sig, err := priv.Sign(nil, digest[:], &ed25519.Options{Hash: crypto.SHA512})
	if err != nil {
		t.Fatal(err)
	}
	return testUpdateArtifact{
		Platform:      platform,
		Arch:          arch,
		URL:           updateArtifactName(testReleaseVersion, updater.CheckRequest{Platform: platform, Arch: arch}),
		Size:          int64(len(artifact)),
		DigestAlgo:    "sha512",
		Digest:        base64.StdEncoding.EncodeToString(digest[:]),
		SignatureAlgo: "ed25519ph",
		Signature:     base64.StdEncoding.EncodeToString(sig),
	}
}

func signTestManifest(t *testing.T, inner []byte, key ed25519.PrivateKey) updateManifestEnvelope {
	t.Helper()
	digest := sha512.Sum512(inner)
	signature, err := key.Sign(nil, digest[:], &ed25519.Options{Hash: crypto.SHA512})
	if err != nil {
		t.Fatal(err)
	}
	return updateManifestEnvelope{SchemaVersion: 1, Manifest: inner, Signature: signature}
}

func testResponse(status int, body []byte) *http.Response {
	return &http.Response{StatusCode: status, Body: io.NopCloser(bytes.NewReader(body))}
}

func testSignedReleaseJSON(artifactSize int, invalidURL bool) []byte {
	const tag = "v" + testReleaseVersion
	mac := updateArtifactName(testReleaseVersion, updater.CheckRequest{Platform: "darwin", Arch: "amd64"})
	exe := updateArtifactName(testReleaseVersion, updater.CheckRequest{Platform: "windows", Arch: "amd64"})
	exeURL := updateAssetURL(tag, exe)
	if invalidURL {
		exeURL = "https://example.test/not-a-github-release/" + exe
	}
	return []byte(fmt.Sprintf(`[
		{"tag_name":"v2.0.0-beta.3","draft":true,"prerelease":true},
		{"tag_name":%q,"prerelease":true,"assets":[
			{"name":"Fireball-Outcome-2.0.0-beta.2-windows-amd64-installer.exe","browser_download_url":%q,"size":%d},
			{"name":"Fireball-Outcome-2.0.0-beta.2-macos-universal.dmg","browser_download_url":%q,"size":%d},
			{"name":%q,"browser_download_url":%q,"size":%d},
			{"name":%q,"browser_download_url":%q,"size":%d}
		]}
	]`, tag,
		updateAssetURL(tag, "Fireball-Outcome-2.0.0-beta.2-windows-amd64-installer.exe"), artifactSize,
		updateAssetURL(tag, "Fireball-Outcome-2.0.0-beta.2-macos-universal.dmg"), artifactSize,
		exe, exeURL, artifactSize, mac, updateAssetURL(tag, mac), artifactSize))
}

func TestUpdaterCheck(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	payload := []byte("synthetic signed updater artifact")
	tests := []struct {
		name, current, platform, arch string
		githubStatus, manifestStatus  int
		invalidURL                    bool
		mutate                        func(*testUpdateManifest)
		mutateEnvelope                func(*updateManifestEnvelope)
		wantCalls                     int
		wantAsset, wantError          string
	}{
		{name: "Windows skips installer", current: "2.0.0-beta.1", platform: "windows", arch: "amd64", wantCalls: 2, wantAsset: "Fireball-Outcome-2.0.0-beta.2-windows-amd64.exe"},
		{name: "macOS Intel", current: "2.0.0-beta.1", platform: "darwin", arch: "amd64", wantCalls: 2, wantAsset: "Fireball-Outcome-2.0.0-beta.2-darwin-amd64-arm64.zip"},
		{name: "macOS Apple Silicon", current: "2.0.0-beta.1", platform: "darwin", arch: "arm64", wantCalls: 2, wantAsset: "Fireball-Outcome-2.0.0-beta.2-darwin-amd64-arm64.zip"},
		{name: "same beta", current: "2.0.0-beta.2", platform: "windows", arch: "amd64", wantCalls: 1},
		{name: "beta older than stable", current: "2.0.0", platform: "darwin", arch: "arm64", wantCalls: 1},
		{name: "missing asset", platform: "windows", arch: "arm64", wantCalls: 1, wantError: "has no asset for windows/arm64"},
		{name: "untrusted GitHub asset URL", invalidURL: true, wantCalls: 1, wantError: "has no asset"},
		{name: "GitHub error", githubStatus: http.StatusBadGateway, wantCalls: 1, wantError: "github: api 502"},
		{name: "missing manifest", manifestStatus: http.StatusNotFound, wantCalls: 2, wantError: "manifest is missing"},
		{name: "manifest network error", manifestStatus: http.StatusBadGateway, wantCalls: 2, wantError: "manifest request failed"},
		{name: "mismatched signed channel", wantCalls: 2, wantError: "does not match", mutate: func(m *testUpdateManifest) { m.Channel = "stable" }},
		{name: "unsigned manifest envelope", wantCalls: 2, wantError: "unsupported or unsigned update manifest envelope", mutateEnvelope: func(e *updateManifestEnvelope) { e.Signature = nil }},
		{name: "unrecognized envelope schema", wantCalls: 2, wantError: "unsupported or unsigned update manifest envelope", mutateEnvelope: func(e *updateManifestEnvelope) { e.SchemaVersion++ }},
		{name: "unrecognized inner schema", wantCalls: 2, wantError: "unsupported Wails update manifest schema", mutate: func(m *testUpdateManifest) { m.SchemaVersion++ }},
		{name: "version modified after signing", wantCalls: 2, wantError: "manifest signature did not verify", mutateEnvelope: func(e *updateManifestEnvelope) {
			e.Manifest = bytes.Replace(e.Manifest, []byte(`"version":"2.0.0-beta.2"`), []byte(`"version":"2.0.0-beta.3"`), 1)
		}},
		{name: "signed old manifest on newer release", wantCalls: 2, wantError: "does not describe the selected release", mutate: func(m *testUpdateManifest) { m.Version = "2.0.0-beta.1" }},
		{name: "manifest version mismatch", wantCalls: 2, wantError: "does not match", mutate: func(m *testUpdateManifest) { m.Version = "2.0.0-beta.3" }},
		{name: "different repository in manifest", wantCalls: 2, wantError: "does not match", mutate: func(m *testUpdateManifest) {
			m.Artifacts[0].URL = "https://github.com/other/project/releases/download/v2.0.0-beta.2/" + m.Artifacts[0].URL
		}},
		{name: "different GitHub tag in manifest", wantCalls: 2, wantError: "does not match", mutate: func(m *testUpdateManifest) { m.Artifacts[0].URL = updateAssetURL("v2.0.0-beta.3", m.Artifacts[0].URL) }},
		{name: "size mismatch", wantCalls: 2, wantError: "does not match", mutate: func(m *testUpdateManifest) { m.Artifacts[0].Size++ }},
		{name: "missing signature", wantCalls: 2, wantError: "requires an Ed25519ph signature", mutate: func(m *testUpdateManifest) { m.Artifacts[0].Signature = "" }},
		{name: "malformed signature", wantCalls: 2, wantError: "signature is not valid base64", mutate: func(m *testUpdateManifest) { m.Artifacts[0].Signature = "???" }},
		{name: "missing digest", wantCalls: 2, wantError: "requires an Ed25519ph signature", mutate: func(m *testUpdateManifest) { m.Artifacts[0].Digest = "" }},
		{name: "wrong algorithm", wantCalls: 2, wantError: "requires an Ed25519ph signature", mutate: func(m *testUpdateManifest) { m.Artifacts[0].SignatureAlgo = "ed25519" }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			current, platform, arch := tt.current, tt.platform, tt.arch
			if current == "" {
				current = "2.0.0-beta.1"
			}
			if platform == "" {
				platform = "windows"
			}
			if arch == "" {
				arch = "amd64"
			}
			manifest := testUpdateManifest{SchemaVersion: 1, Version: testReleaseVersion, Channel: "prerelease", Artifacts: []testUpdateArtifact{
				signedTestArtifact(t, priv, payload, "windows", "amd64"),
				signedTestArtifact(t, priv, payload, "darwin", "amd64"),
				signedTestArtifact(t, priv, payload, "darwin", "arm64"),
			}}
			if tt.mutate != nil {
				tt.mutate(&manifest)
			}
			inner, err := json.Marshal(manifest)
			if err != nil {
				t.Fatal(err)
			}
			outer := signTestManifest(t, inner, priv)
			if tt.mutateEnvelope != nil {
				tt.mutateEnvelope(&outer)
			}
			body, err := json.Marshal(outer)
			if err != nil {
				t.Fatal(err)
			}
			var requests atomic.Int32
			client := &http.Client{Transport: updateTransport(func(req *http.Request) (*http.Response, error) {
				requests.Add(1)
				if req.Method != http.MethodGet {
					t.Fatalf("unexpected method %s", req.Method)
				}
				switch req.URL.Host {
				case "api.github.com":
					wantURL := "https://api.github.com/repos/CatSprite-dev/fireball/releases?per_page=10"
					released := testSignedReleaseJSON(len(payload), tt.invalidURL)
					if current == "2.0.0" {
						wantURL = "https://api.github.com/repos/CatSprite-dev/fireball/releases/latest"
						var releases []json.RawMessage
						if err := json.Unmarshal(released, &releases); err != nil {
							t.Fatal(err)
						}
						released = releases[1]
					}
					if req.URL.String() != wantURL {
						t.Fatalf("unexpected API path %s, want %s", req.URL, wantURL)
					}
					status := tt.githubStatus
					if status == 0 {
						status = http.StatusOK
					}
					return testResponse(status, released), nil
				case "github.com":
					withoutQuery := *req.URL
					withoutQuery.RawQuery = ""
					if withoutQuery.String() != updateAssetURL("v"+testReleaseVersion, updateManifestFilename) {
						t.Fatalf("Check fetched something other than the exact release manifest: %s", req.URL)
					}
					status := tt.manifestStatus
					if status == 0 {
						status = http.StatusOK
					}
					return testResponse(status, body), nil
				default:
					t.Fatalf("unexpected network target %s", req.URL)
					return nil, nil
				}
			})}
			cfg, err := updateConfigWithKey("0.0.0-dev", client, pub)
			if err != nil {
				t.Fatal(err)
			}
			if cfg.CurrentVersion != "0.0.0-dev" || cfg.Window != updater.WindowNone || cfg.CheckInterval != 0 {
				t.Fatalf("unexpected updater config: version=%q window=%T interval=%s", cfg.CurrentVersion, cfg.Window, cfg.CheckInterval)
			}
			cfg.CurrentVersion, cfg.Platform, cfg.Arch = current, platform, arch
			u := updater.New(checkHost{})
			if err := u.Init(cfg); err != nil {
				t.Fatal(err)
			}
			if got := requests.Load(); got != 0 {
				t.Fatalf("Init made %d HTTP requests", got)
			}
			release, err := u.Check(t.Context())
			if int(requests.Load()) != tt.wantCalls {
				t.Errorf("Check made %d requests, want %d", requests.Load(), tt.wantCalls)
			}
			if tt.wantError != "" {
				if release != nil || err == nil || !strings.Contains(err.Error(), tt.wantError) {
					t.Fatalf("Check = (%v, %v), want no release and error containing %q", release, err, tt.wantError)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if tt.wantAsset == "" {
				if release != nil {
					t.Fatalf("unexpected release %+v", release)
				}
				return
			}
			if release == nil || release.Version != testReleaseVersion || release.Artifact.Filename != tt.wantAsset || release.Verification == nil {
				t.Fatalf("Check returned %+v, want signed beta.2 with asset %q", release, tt.wantAsset)
			}
		})
	}
}

func TestUpdaterStableRelease(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	const version = "2.0.1"
	oldVersion := []byte(testReleaseVersion)
	body := []byte("synthetic signed stable release")
	artifact := signedTestArtifact(t, priv, body, "windows", "amd64")
	artifact.URL = strings.Replace(artifact.URL, string(oldVersion), version, 1)
	manifest, err := json.Marshal(testUpdateManifest{
		SchemaVersion: 1, Version: version, Channel: "stable", Artifacts: []testUpdateArtifact{artifact},
	})
	if err != nil {
		t.Fatal(err)
	}
	signed, err := json.Marshal(signTestManifest(t, manifest, priv))
	if err != nil {
		t.Fatal(err)
	}
	list := bytes.ReplaceAll(testSignedReleaseJSON(len(body), false), oldVersion, []byte(version))
	list = bytes.ReplaceAll(list, []byte(`"prerelease":true`), []byte(`"prerelease":false`))
	var releases []json.RawMessage
	if err := json.Unmarshal(list, &releases); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct{ current, route string }{
		{"2.0.0", "latest"},
		{"2.0.0+build-with-hyphen", "latest"},
		{"2.0.0-beta.1", "list"},
	} {
		t.Run(test.current, func(t *testing.T) {
			client := &http.Client{Transport: updateTransport(func(req *http.Request) (*http.Response, error) {
				if req.URL.String() == updateAssetURL("v"+version, updateManifestFilename) {
					return testResponse(http.StatusOK, signed), nil
				}
				if req.URL.String() == "https://api.github.com/repos/CatSprite-dev/fireball/releases/latest" && test.route == "latest" {
					return testResponse(http.StatusOK, releases[1]), nil
				}
				if req.URL.String() == "https://api.github.com/repos/CatSprite-dev/fireball/releases?per_page=10" && test.route == "list" {
					return testResponse(http.StatusOK, list), nil
				}
				t.Fatalf("unexpected network target %s for %s", req.URL, test.route)
				return nil, nil
			})}
			cfg, err := updateConfigWithKey("0.0.0-dev", client, pub)
			if err != nil {
				t.Fatal(err)
			}
			rel, err := cfg.Providers[0].Check(t.Context(), updater.CheckRequest{
				CurrentVersion: test.current, Platform: "windows", Arch: "amd64",
			})
			if err != nil || rel == nil || rel.Version != version || rel.Channel != "stable" {
				t.Fatalf("Check = (%+v, %v), want a signed stable release", rel, err)
			}
		})
	}
}

func TestUpdaterDownloadVerification(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	_, otherPriv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	original := []byte("synthetic release executable bytes")
	tests := []struct {
		name      string
		key       ed25519.PrivateKey
		body      []byte
		status    int
		wantError string
	}{
		{name: "valid release"},
		{name: "wrong signing key", key: otherPriv, wantError: "signature did not verify"},
		{name: "damaged payload", body: []byte(strings.Repeat("X", len(original))), wantError: "digest mismatch"},
		{name: "truncated payload", body: original[:len(original)-1], wantError: "smaller than"},
		{name: "oversize payload", body: append(bytes.Clone(original), '!'), wantError: "exceeds"},
		{name: "download error", status: http.StatusBadGateway, wantError: "download: HTTP 502"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			signer := tt.key
			if signer == nil {
				signer = priv
			}
			art := signedTestArtifact(t, signer, original, "windows", "amd64")
			inner, err := json.Marshal(testUpdateManifest{SchemaVersion: 1, Version: testReleaseVersion, Channel: "prerelease", Artifacts: []testUpdateArtifact{art}})
			if err != nil {
				t.Fatal(err)
			}
			manifest, err := json.Marshal(signTestManifest(t, inner, priv))
			if err != nil {
				t.Fatal(err)
			}
			var downloads atomic.Int32
			client := &http.Client{Transport: updateTransport(func(req *http.Request) (*http.Response, error) {
				switch {
				case req.URL.Host == "api.github.com":
					return testResponse(http.StatusOK, testSignedReleaseJSON(len(original), false)), nil
				case strings.HasSuffix(req.URL.Path, "/"+updateManifestFilename):
					return testResponse(http.StatusOK, manifest), nil
				case req.URL.String() == updateAssetURL("v"+testReleaseVersion, art.URL):
					downloads.Add(1)
					body := tt.body
					if body == nil {
						body = original
					}
					status := tt.status
					if status == 0 {
						status = http.StatusOK
					}
					return testResponse(status, body), nil
				default:
					t.Fatalf("unexpected network target %s", req.URL)
					return nil, nil
				}
			})}
			cfg, err := updateConfigWithKey("0.0.0-dev", client, pub)
			if err != nil {
				t.Fatal(err)
			}
			cfg.CurrentVersion, cfg.Platform, cfg.Arch = "2.0.0-beta.1", "windows", "amd64"
			u := updater.New(checkHost{})
			if err := u.Init(cfg); err != nil {
				t.Fatal(err)
			}
			rel, err := u.Check(t.Context())
			if err != nil || rel == nil {
				t.Fatalf("Check = (%v, %v)", rel, err)
			}
			if downloads.Load() != 0 {
				t.Fatal("check downloaded artifact before consent")
			}
			err = u.DownloadAndInstall(t.Context())
			if downloads.Load() != 1 {
				t.Fatalf("got %d downloads, want 1", downloads.Load())
			}
			if tt.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantError) || u.State() != updater.StateError || u.DownloadedPath() != "" {
					t.Fatalf("got error %v / state %s / artifact %q, want %q without a staged artifact", err, u.State(), u.DownloadedPath(), tt.wantError)
				}
				return
			}
			if err != nil || u.State() != updater.StateReady || u.DownloadedPath() == "" {
				t.Fatalf("staging failed: %v / %s", err, u.State())
			}
			t.Cleanup(func() { _ = os.RemoveAll(filepath.Dir(u.DownloadedPath())) })
			if got, err := os.ReadFile(u.DownloadedPath()); err != nil || !bytes.Equal(got, original) {
				t.Fatalf("staged payload = %q, %v", got, err)
			}
		})
	}
}

func TestUpdaterNetworkErrorsHideRedirectURL(t *testing.T) {
	err := withoutUpdateRequestURL(&url.Error{
		Op: "Get", URL: "https://release-assets.githubusercontent.com/update?token=synthetic-secret",
		Err: errors.New("disconnected"),
	})
	if err == nil || err.Error() != "update network request failed" {
		t.Errorf("unexpected network error %v", err)
	}
}

func TestUpdaterRedirectPolicy(t *testing.T) {
	client := updateHTTPClient(nil)
	for _, tt := range []struct {
		target  string
		allowed bool
	}{
		{"https://release-assets.githubusercontent.com/download", true},
		{"http://github.com/download", false},
		{"https://github.com.example.test/download", false},
		{"https://github.com@example.test/download", false},
		{"https://github.com:8443/download", false},
	} {
		t.Run(tt.target, func(t *testing.T) {
			req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, tt.target, nil)
			if err != nil {
				t.Fatal(err)
			}
			if got := client.CheckRedirect(req, nil) == nil; got != tt.allowed {
				t.Errorf("redirect allowed = %v, want %v", got, tt.allowed)
			}
		})
	}
}

type updateTransport func(*http.Request) (*http.Response, error)

func (fn updateTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return fn(req)
}

type checkHost struct{ updater.Host }

func (checkHost) Emit(string, ...any) bool { return false }
