// Package update checks the public release feed and stages verified Windows installers.
// It is deliberately independent of the clipboard and hotkey paths.
package update

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/snipwise/agent/internal/platform"
)

const (
	maxFeedBytes     = 2 << 20
	maxManifestBytes = 4 << 10
	maxInstallerSize = 300 << 20
	channel          = "beta"
)

var versionPattern = regexp.MustCompile(`^[0-9]{1,9}\.[0-9]{1,9}\.[0-9]{1,9}$`)

// Ready is kept in memory until normal shutdown. Verify checks the file again
// immediately before launch, so a modified staged installer is never run.
type Ready struct {
	Path    string
	Version string
	hash    []byte
	size    int64
	store   platform.UpdateStore
}

func (r Ready) Verify() bool { return r.store != nil && r.store.Verify(r.Path, r.hash, r.size) }

// Manifest is signed as exact JSON bytes; a release cannot redirect an agent
// to an arbitrary installer without the owner's offline update signing key.
type Manifest struct {
	Version       string `json:"version"`
	Channel       string `json:"channel"`
	InstallerName string `json:"installerName"`
	SHA256        string `json:"sha256"`
	Size          int64  `json:"size"`
}

type release struct {
	TagName    string  `json:"tag_name"`
	Draft      bool    `json:"draft"`
	Prerelease bool    `json:"prerelease"`
	Assets     []asset `json:"assets"`
}

type asset struct {
	Name string `json:"name"`
	URL  string `json:"browser_download_url"`
	Size int64  `json:"size"`
}

type Client struct {
	HTTP      *http.Client
	FeedURL   string
	PublicKey ed25519.PublicKey
	Current   string
	Store     platform.UpdateStore
}

// Check downloads at most one newer beta installer and returns its staged path.
// A missing release or an offline machine is harmless to the agent caller.
func (c Client) Check(ctx context.Context) (*Ready, error) {
	if !versionPattern.MatchString(c.Current) || len(c.PublicKey) != ed25519.PublicKeySize || c.Store == nil {
		return nil, errors.New("update: invalid build configuration")
	}
	if err := requireHTTPS(c.FeedURL); err != nil {
		return nil, err
	}
	httpClient := c.HTTP
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 30 * time.Second}
	}
	feedBytes, err := get(ctx, httpClient, c.FeedURL, maxFeedBytes)
	if err != nil {
		return nil, err
	}
	var releases []release
	if err := json.Unmarshal(feedBytes, &releases); err != nil {
		return nil, fmt.Errorf("update: decode releases: %w", err)
	}
	var newest *release
	var newestVersion string
	for i := range releases {
		r := &releases[i]
		version := strings.TrimPrefix(r.TagName, "beta-")
		if r.Draft || !r.Prerelease || r.TagName != "beta-"+version || !versionPattern.MatchString(version) || compare(version, c.Current) <= 0 {
			continue
		}
		if newest == nil || compare(version, newestVersion) > 0 {
			newest, newestVersion = r, version
		}
	}
	if newest == nil {
		return nil, nil
	}
	manifestAsset, ok := findAsset(newest.Assets, "snipwise-update.json")
	if !ok {
		return nil, errors.New("update: release has no manifest")
	}
	signatureAsset, ok := findAsset(newest.Assets, "snipwise-update.json.sig")
	if !ok {
		return nil, errors.New("update: release has no manifest signature")
	}
	manifestBytes, err := get(ctx, httpClient, manifestAsset.URL, maxManifestBytes)
	if err != nil {
		return nil, err
	}
	signatureBytes, err := get(ctx, httpClient, signatureAsset.URL, 256)
	if err != nil {
		return nil, err
	}
	signature, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(signatureBytes)))
	if err != nil || !ed25519.Verify(c.PublicKey, manifestBytes, signature) {
		return nil, errors.New("update: manifest signature invalid")
	}
	var manifest Manifest
	if err := json.Unmarshal(manifestBytes, &manifest); err != nil {
		return nil, fmt.Errorf("update: decode manifest: %w", err)
	}
	name := "SnipWise-Setup-" + newestVersion + "-x64.exe"
	if manifest.Version != newestVersion || manifest.Channel != channel || manifest.InstallerName != name || manifest.Size < 1 || manifest.Size > maxInstallerSize || len(manifest.SHA256) != 64 {
		return nil, errors.New("update: manifest does not match release")
	}
	expectedHash, err := hex.DecodeString(manifest.SHA256)
	if err != nil {
		return nil, errors.New("update: invalid installer hash")
	}
	installer, ok := findAsset(newest.Assets, name)
	if !ok || installer.Size != manifest.Size {
		return nil, errors.New("update: installer asset does not match manifest")
	}
	if err := requireHTTPS(installer.URL); err != nil {
		return nil, err
	}
	path, err := c.Store.Path(name)
	if err != nil {
		return nil, err
	}
	ready := &Ready{Path: path, Version: newestVersion, hash: expectedHash, size: manifest.Size, store: c.Store}
	if ready.Verify() {
		return ready, nil
	}
	if err := download(ctx, httpClient, installer.URL, name, c.Store, expectedHash, manifest.Size); err != nil {
		return nil, err
	}
	return ready, nil
}

func findAsset(assets []asset, name string) (asset, bool) {
	for _, item := range assets {
		if item.Name == name {
			return item, true
		}
	}
	return asset{}, false
}

func compare(a, b string) int {
	ap, bp := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < 3; i++ {
		an, aErr := strconv.ParseUint(ap[i], 10, 64)
		bn, bErr := strconv.ParseUint(bp[i], 10, 64)
		if aErr != nil || bErr != nil {
			return 0 // Callers validate both versions before comparing.
		}
		if an > bn {
			return 1
		}
		if an < bn {
			return -1
		}
	}
	return 0
}

func requireHTTPS(rawURL string) error {
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil {
		return errors.New("update: HTTPS required")
	}
	return nil
}

func get(ctx context.Context, client *http.Client, url string, limit int64) ([]byte, error) {
	if err := requireHTTPS(url); err != nil {
		return nil, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Accept", "application/vnd.github+json")
	response, err := client.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.Request.URL.Scheme != "https" {
		return nil, errors.New("update: HTTPS redirect required")
	}
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("update: download returned HTTP %d", response.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, errors.New("update: response exceeds size limit")
	}
	return data, nil
}

func download(ctx context.Context, client *http.Client, url, name string, store platform.UpdateStore, expectedHash []byte, size int64) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.Request.URL.Scheme != "https" {
		return errors.New("update: HTTPS redirect required")
	}
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("update: installer returned HTTP %d", response.StatusCode)
	}
	if response.ContentLength > size {
		return errors.New("update: installer exceeds signed size")
	}
	_, err = store.Stage(name, response.Body, expectedHash, size)
	return err
}
