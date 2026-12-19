package update

import (
	"bytes"
	"context"
	"crypto"
	"crypto/ed25519"
	"crypto/sha512"
	"crypto/x509"
	_ "embed"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/wailsapp/wails/v3/pkg/updater"
	"github.com/wailsapp/wails/v3/pkg/updater/providers/endpoint"
	"github.com/wailsapp/wails/v3/pkg/updater/providers/github"
)

const (
	updateRepository       = "CatSprite-dev/fireball"
	updateManifestFilename = "fireball-update-manifest.json"
	maxUpdateArtifactBytes = 128 << 20
	maxUpdateManifestBytes = 256 << 10
)

//go:embed keys/updater.pub
var updaterPublicKey []byte

func Config(version string, client *http.Client) (updater.Config, error) {
	return updateConfigWithKey(version, client, updaterPublicKey)
}

func updateConfigWithKey(version string, client *http.Client, publicKey []byte) (updater.Config, error) {
	key, err := updatePublicKey(publicKey)
	if err != nil {
		return updater.Config{}, err
	}
	httpClient := updateHTTPClient(client)
	config := github.Config{
		Repository:   updateRepository,
		AssetMatcher: matchUpdateAsset,
		HTTPClient:   httpClient,
	}
	stable, err := github.New(config)
	if err != nil {
		return updater.Config{}, fmt.Errorf("create stable GitHub update provider: %w", err)
	}
	config.Prerelease = true
	prerelease, err := github.New(config)
	if err != nil {
		return updater.Config{}, fmt.Errorf("create prerelease GitHub update provider: %w", err)
	}
	return updater.Config{
		CurrentVersion: version,
		Providers:      []updater.Provider{&signedGitHubUpdates{stable: stable, prerelease: prerelease, client: httpClient, key: key}},
		PublicKey:      bytes.Clone(publicKey),
		Window:         updater.WindowNone,
	}, nil
}

func updatePublicKey(key []byte) (ed25519.PublicKey, error) {
	if len(key) == ed25519.PublicKeySize {
		return ed25519.PublicKey(bytes.Clone(key)), nil
	}
	block, rest := pem.Decode(key)
	if block == nil || block.Type != "PUBLIC KEY" || len(rest) != 0 {
		return nil, errors.New("invalid update public key PEM")
	}
	parsed, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("invalid update public key: %w", err)
	}
	publicKey, ok := parsed.(ed25519.PublicKey)
	if !ok {
		return nil, errors.New("update public key is not Ed25519")
	}
	return publicKey, nil
}

// GitHub provider Wails v3.0.0 умеет найти релиз и скачать файл, но не
// загружает подписи. Endpoint provider читает штатный manifest этого же тега.
type signedGitHubUpdates struct {
	stable     *github.Provider
	prerelease *github.Provider
	client     *http.Client
	key        ed25519.PublicKey
}

func (p *signedGitHubUpdates) Name() string { return p.stable.Name() }

func updateAllowsPrerelease(version string) bool {
	core, _, _ := strings.Cut(version, "+")
	return strings.Contains(core, "-")
}

func (p *signedGitHubUpdates) Check(ctx context.Context, req updater.CheckRequest) (*updater.Release, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	provider := p.stable
	if updateAllowsPrerelease(req.CurrentVersion) {
		provider = p.prerelease
	}
	release, err := provider.Check(ctx, req)
	if err != nil || release == nil {
		return nil, withoutUpdateRequestURL(err)
	}
	if provider == p.stable && release.Channel != "stable" {
		return nil, errors.New("stable update channel returned a prerelease")
	}
	tag, _ := release.Metadata["github.release.tag"].(string)
	wantName := updateArtifactName(release.Version, req)
	wantURL := updateAssetURL(tag, wantName)
	actualURL, _ := release.Metadata["github.asset.url"].(string)
	if tag != "v"+release.Version || wantName == "" || release.Artifact.Filename != wantName || actualURL != wantURL {
		return nil, errors.New("release artifact does not match the repository, tag or platform")
	}
	if release.Artifact.Size <= 0 || release.Artifact.Size > maxUpdateArtifactBytes {
		return nil, errors.New("release artifact size is outside the allowed range")
	}

	manifestURL := updateAssetURL(tag, updateManifestFilename)
	signedManifest, err := p.fetchManifest(ctx, manifestURL)
	if err != nil {
		return nil, err
	}
	// Повторно сеть не вызываем: Wails получает именно проверенные байты.
	mem := &http.Client{Transport: updateRoundTripper(func(req *http.Request) (*http.Response, error) {
		u := *req.URL
		u.RawQuery = ""
		if req.Method != http.MethodGet || u.String() != manifestURL {
			return nil, errors.New("unexpected in-memory update manifest request")
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(signedManifest)), Request: req}, nil
	})}
	manifest, err := endpoint.New(endpoint.Config{URL: manifestURL, HTTPClient: mem})
	if err != nil {
		return nil, fmt.Errorf("create update manifest provider: %w", err)
	}
	candidate, err := manifest.Check(ctx, req)
	if err != nil {
		return nil, fmt.Errorf("read update manifest: %w", err)
	}
	if candidate == nil {
		return nil, errors.New("update manifest is missing or does not describe the selected release")
	}
	manifestAssetURL, _ := candidate.Metadata["endpoint.artifact.url"].(string)
	if candidate.Version != release.Version || candidate.Channel != release.Channel || candidate.Artifact != release.Artifact || manifestAssetURL != wantURL {
		return nil, errors.New("update manifest does not match the selected release artifact")
	}
	v := candidate.Verification
	if v == nil || v.SignatureAlgo != "ed25519ph" || len(v.Signature) != ed25519.SignatureSize ||
		v.DigestAlgo != "sha512" || len(v.Digest) != sha512.Size {
		return nil, errors.New("update manifest requires an Ed25519ph signature and SHA-512 digest")
	}

	// Wails проверит подпись над скачанными байтами закреплённым ключом до
	// распаковки архива или передачи файла установщику.
	release.Verification = v
	release.Name = candidate.Name
	release.Notes = candidate.Notes
	release.PublishedAt = candidate.PublishedAt
	return release, nil
}

type updateRoundTripper func(*http.Request) (*http.Response, error)

func (f updateRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func (p *signedGitHubUpdates) fetchManifest(ctx context.Context, manifestURL string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, manifestURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch update manifest: %w", withoutUpdateRequestURL(err))
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusNotFound, http.StatusNoContent:
		return nil, errors.New("update manifest is missing")
	case http.StatusOK:
	default:
		return nil, fmt.Errorf("update manifest request failed: HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxUpdateManifestBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read update manifest envelope: %w", err)
	}
	if len(body) > maxUpdateManifestBytes {
		return nil, errors.New("update manifest envelope exceeds the allowed size")
	}
	return verifyUpdateManifest(body, p.key)
}

type updateManifestEnvelope struct {
	SchemaVersion int    `json:"schemaVersion"`
	Manifest      []byte `json:"manifest"`
	Signature     []byte `json:"signature"`
}

func verifyUpdateManifest(body []byte, key ed25519.PublicKey) ([]byte, error) {
	var envelope updateManifestEnvelope
	if err := json.Unmarshal(body, &envelope); err != nil {
		return nil, fmt.Errorf("decode update manifest envelope: %w", err)
	}
	if envelope.SchemaVersion != 1 || len(envelope.Manifest) == 0 || len(envelope.Signature) != ed25519.SignatureSize {
		return nil, errors.New("unsupported or unsigned update manifest envelope")
	}
	// Тот же Ed25519ph, что использует `wails3 updater sign`. Подпись
	// покрывает исходные байты, включая версию, платформы и URL.
	digest := sha512.Sum512(envelope.Manifest)
	if len(key) != ed25519.PublicKeySize {
		return nil, errors.New("invalid Ed25519 update public key length")
	}
	if err := ed25519.VerifyWithOptions(key, digest[:], envelope.Signature, &ed25519.Options{Hash: crypto.SHA512}); err != nil {
		return nil, errors.New("update manifest signature did not verify")
	}
	var inner struct {
		SchemaVersion int `json:"schemaVersion"`
	}
	if err := json.Unmarshal(envelope.Manifest, &inner); err != nil {
		return nil, fmt.Errorf("decode signed update manifest: %w", err)
	}
	if inner.SchemaVersion != 1 {
		return nil, errors.New("unsupported Wails update manifest schema")
	}
	return envelope.Manifest, nil
}

func (p *signedGitHubUpdates) Download(ctx context.Context, rel *updater.Release, dst io.Writer, progress func(written, total int64)) error {
	w := &sizedUpdateWriter{dst: dst, remaining: rel.Artifact.Size}
	if err := p.stable.Download(ctx, rel, w, progress); err != nil {
		return withoutUpdateRequestURL(err)
	}
	if w.remaining != 0 {
		return errors.New("downloaded update is smaller than the selected release artifact")
	}
	return nil
}

// Переадресации GitHub могут содержать временный токен в URL.
func withoutUpdateRequestURL(err error) error {
	var requestError *url.Error
	if !errors.As(err, &requestError) {
		return err
	}
	switch {
	case errors.Is(err, context.Canceled):
		return context.Canceled
	case errors.Is(err, context.DeadlineExceeded):
		return context.DeadlineExceeded
	default:
		return errors.New("update network request failed")
	}
}

type sizedUpdateWriter struct {
	dst       io.Writer
	remaining int64
}

func (w *sizedUpdateWriter) Write(b []byte) (int, error) {
	if int64(len(b)) > w.remaining {
		return 0, errors.New("downloaded update exceeds the selected release artifact size")
	}
	n, err := w.dst.Write(b)
	w.remaining -= int64(n)
	if err == nil && n != len(b) {
		err = io.ErrShortWrite
	}
	return n, err
}

func matchUpdateAsset(req updater.CheckRequest, assets []github.ReleaseAsset) int {
	match := -1
	for i, asset := range assets {
		const prefix = "https://github.com/" + updateRepository + "/releases/download/v"
		tail, ok := strings.CutPrefix(asset.URL, prefix)
		if !ok {
			continue
		}
		escapedVersion, _, ok := strings.Cut(tail, "/")
		if !ok {
			continue
		}
		version, err := url.PathUnescape(escapedVersion)
		if err != nil {
			continue
		}
		name := updateArtifactName(version, req)
		if name == "" || asset.Name != name || asset.URL != updateAssetURL("v"+version, name) {
			continue
		}
		if match != -1 {
			return -1
		}
		match = i
	}
	return match
}

func updateArtifactName(version string, req updater.CheckRequest) string {
	switch {
	case req.Platform == "windows" && req.Arch == "amd64":
		return "Fireball-Outcome-" + version + "-windows-amd64.exe"
	case req.Platform == "darwin" && (req.Arch == "amd64" || req.Arch == "arm64"):
		return "Fireball-Outcome-" + version + "-darwin-amd64-arm64.zip"
	default:
		return ""
	}
}

func updateAssetURL(tag, name string) string {
	return "https://github.com/" + updateRepository + "/releases/download/" + url.PathEscape(tag) + "/" + url.PathEscape(name)
}

func updateHTTPClient(source *http.Client) *http.Client {
	var client http.Client
	if source != nil {
		client = *source
	}
	if client.Timeout == 0 {
		client.Timeout = 5 * time.Minute
	}
	previous := client.CheckRedirect
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if req.URL.Scheme != "https" || req.URL.User != nil || len(via) >= 5 {
			return errors.New("unexpected update redirect")
		}
		switch req.URL.Host {
		case "github.com", "api.github.com", "release-assets.githubusercontent.com", "objects.githubusercontent.com", "github-releases.githubusercontent.com":
		default:
			return errors.New("update redirected outside GitHub Releases")
		}
		if previous != nil {
			return previous(req, via)
		}
		return nil
	}
	return &client
}
