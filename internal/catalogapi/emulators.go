package catalogapi

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/KdotIV/NostalgiaCade/internal/emucatalog"
)

const emulatorRefreshInterval = 10 * time.Minute
const emulatorRefreshTimeout = 2 * time.Minute
const maxEmulatorBytes int64 = 1024 * 1024 * 1024

// The API selects releases and publishes their complete integrity metadata in
// one transaction. Installed cabinets keep their existing emulator profiles.
type emulatorCatalog struct {
	db      *sql.DB
	mu      sync.Mutex
	checked time.Time
	running chan struct{}
	client  *http.Client
}

func (c *emulatorCatalog) get(ctx context.Context, force bool) (emucatalog.Catalog, error) {
	// Concurrent callers share a refresh; waiting callers remain cancelable.
	for {
		c.mu.Lock()
		if done := c.running; done != nil {
			c.mu.Unlock()
			select {
			case <-ctx.Done():
				return emucatalog.Catalog{}, ctx.Err()
			case <-done:
			}
			force = false
			continue
		}
		if !force && time.Since(c.checked) < emulatorRefreshInterval {
			c.mu.Unlock()
			catalog, err := emucatalog.Export(ctx, c.db)
			if err == nil {
				err = catalog.Validate()
			}
			return catalog, err
		}
		c.running = make(chan struct{})
		c.mu.Unlock()
		break
	}
	succeeded := false
	defer func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		if succeeded {
			c.checked = time.Now()
		}
		close(c.running)
		c.running = nil
	}()
	catalog, err := emucatalog.Export(ctx, c.db)
	if err != nil {
		return catalog, err
	}
	updated, err := refreshEmulators(ctx, catalog, c.client)
	if err != nil {
		return catalog, err
	}
	if len(updated.Packages) > 0 {
		if err = emucatalog.Publish(ctx, c.db, updated, "ncade-catalog-api/upstream-refresh"); err != nil {
			return catalog, err
		}
		catalog, err = emucatalog.Export(ctx, c.db)
		if err != nil {
			return catalog, err
		}
	}
	err = catalog.Validate()
	succeeded = err == nil
	return catalog, err
}

func refreshEmulators(ctx context.Context, catalog emucatalog.Catalog, client *http.Client) (emucatalog.Catalog, error) {
	updated := emucatalog.Catalog{Version: 1}
	if err := catalog.Validate(); err != nil {
		return updated, err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	type result struct {
		pkg     emucatalog.Package
		changed bool
		err     error
	}
	results := make([]result, len(catalog.Packages))
	var workers sync.WaitGroup
	// Catalog validation limits supported slugs to the five known providers.
	for i, p := range catalog.Packages {
		workers.Go(func() {
			results[i].pkg, results[i].changed, results[i].err = refreshEmulator(ctx, client, p)
			if results[i].err != nil {
				cancel()
			}
		})
	}
	workers.Wait()
	for i, result := range results {
		if result.err != nil {
			return emucatalog.Catalog{}, fmt.Errorf("%s release refresh failed: %w", catalog.Packages[i].Slug, result.err)
		}
		if result.changed {
			updated.Packages = append(updated.Packages, result.pkg)
		}
	}
	return updated, nil
}

type upstreamAsset struct {
	ID      int64     `json:"id"`
	Name    string    `json:"name"`
	URL     string    `json:"browser_download_url"`
	Digest  string    `json:"digest"`
	Size    int64     `json:"size"`
	Updated time.Time `json:"updated_at"`
}
type upstreamRelease struct {
	Draft      bool            `json:"draft"`
	Prerelease bool            `json:"prerelease"`
	Tag        string          `json:"tag_name"`
	Name       string          `json:"name"`
	Assets     []upstreamAsset `json:"assets"`
}

var stableReleaseTag = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+$`)
var dolphinReleaseVersion = regexp.MustCompile(`^[0-9]{4}[a-z]?$`)
var rpcs3Build = regexp.MustCompile(`^build-[0-9a-f]{40}$`)
var rpcs3Version = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+-[0-9]+$`)

func refreshEmulator(ctx context.Context, client *http.Client, p emucatalog.Package) (emucatalog.Package, bool, error) {
	var version string
	var asset upstreamAsset
	switch p.Slug {
	case "dolphin":
		var release struct {
			Version   string `json:"shortrev"`
			Artifacts []struct {
				System string `json:"system"`
				URL    string `json:"url"`
			} `json:"artifacts"`
		}
		if err := releaseJSON(ctx, client, "https://dolphin-emu.org/update/latest/beta", &release); err != nil {
			return p, false, err
		}
		if !dolphinReleaseVersion.MatchString(release.Version) {
			return p, false, fmt.Errorf("invalid Dolphin release version")
		}
		version = release.Version
		name := "dolphin-" + version + "-x64.7z"
		expected := "https://dl.dolphin-emu.org/releases/" + version + "/" + name
		matches := 0
		for _, file := range release.Artifacts {
			if file.System != "Windows x64" {
				continue
			}
			matches++
			if file.URL != expected {
				return p, false, fmt.Errorf("unexpected Dolphin release URL")
			}
			asset = upstreamAsset{Name: name, URL: file.URL}
		}
		if matches != 1 {
			return p, false, fmt.Errorf("expected one Dolphin Windows x64 asset")
		}
	case "duckstation", "pcsx2", "rpcs3", "eden":
		endpoints := map[string]string{
			"duckstation": "https://api.github.com/repos/stenzek/duckstation/releases/tags/latest",
			"pcsx2":       "https://api.github.com/repos/PCSX2/pcsx2/releases/latest",
			"rpcs3":       "https://api.github.com/repos/RPCS3/rpcs3-binaries-win/releases/latest",
			"eden":        "https://git.eden-emu.dev/api/v1/repos/eden-emu/eden/releases/latest",
		}
		var release upstreamRelease
		if err := releaseJSON(ctx, client, endpoints[p.Slug], &release); err != nil {
			return p, false, err
		}
		if release.Draft || release.Prerelease {
			return p, false, fmt.Errorf("upstream release is draft or prerelease")
		}
		var name, prefix string
		switch p.Slug {
		case "duckstation":
			if release.Tag != "latest" {
				return p, false, fmt.Errorf("unexpected DuckStation channel")
			}
			name, prefix = "duckstation-windows-x64-release.zip", "https://github.com/stenzek/duckstation/releases/download/latest/"
		case "pcsx2":
			if !stableReleaseTag.MatchString(release.Tag) {
				return p, false, fmt.Errorf("invalid PCSX2 stable version")
			}
			version = release.Tag
			name, prefix = "pcsx2-"+version+"-windows-x64-Qt.7z", "https://github.com/PCSX2/pcsx2/releases/download/"+version+"/"
		case "rpcs3":
			if !rpcs3Build.MatchString(release.Tag) || !rpcs3Version.MatchString(release.Name) {
				return p, false, fmt.Errorf("invalid RPCS3 build version")
			}
			version = release.Name
			name, prefix = "rpcs3-v"+version+"-"+strings.TrimPrefix(release.Tag, "build-")[:8]+"_win64_msvc.7z", "https://github.com/RPCS3/rpcs3-binaries-win/releases/download/"+release.Tag+"/"
		case "eden":
			if !stableReleaseTag.MatchString(release.Tag) {
				return p, false, fmt.Errorf("invalid Eden stable version")
			}
			version = release.Tag
			name, prefix = "Eden-Windows-"+version+"-amd64-clang-pgo.zip", "https://stable.eden-emu.dev/"+version+"/"
		}
		matches := 0
		for _, file := range release.Assets {
			if file.Name != name {
				continue
			}
			matches++
			if file.URL != prefix+name || file.ID <= 0 {
				return p, false, fmt.Errorf("unexpected official release asset")
			}
			asset = file
		}
		if matches != 1 {
			return p, false, fmt.Errorf("expected one official Windows x64 asset")
		}
		if p.Slug == "duckstation" {
			if asset.Updated.IsZero() {
				return p, false, fmt.Errorf("rolling asset timestamp missing")
			}
			version = fmt.Sprintf("rolling-%s-%d", asset.Updated.UTC().Format("20060102-150405"), asset.ID)
		}
	default:
		return p, false, fmt.Errorf("unsupported release provider")
	}
	hash := strings.TrimPrefix(asset.Digest, "sha256:")
	size := asset.Size
	if asset.Digest != "" {
		if !strings.HasPrefix(asset.Digest, "sha256:") || !digest.MatchString(hash) || size <= 0 || size > maxEmulatorBytes {
			return p, false, fmt.Errorf("invalid upstream size or SHA-256")
		}
	} else {
		// GitHub supplies SHA-256. A missing digest there is an incomplete upload,
		// not a reason to skip publisher integrity information.
		if p.Slug != "dolphin" && p.Slug != "eden" {
			return p, false, fmt.Errorf("official asset checksum missing")
		}
		// These two feeds omit checksums. Reuse already verified versioned bytes;
		// stream and hash newly discovered packages on the server before publication.
		if p.URL == asset.URL && (p.Version == version || strings.HasPrefix(p.Version, version+"-revision-")) && (size == 0 || size == p.Bytes) {
			return p, false, nil
		}
		var err error
		hash, size, err = hashEmulatorRelease(ctx, client, asset.URL, size)
		if err != nil {
			return p, false, err
		}
	}
	if p.URL == asset.URL && p.SHA256 == hash && p.Bytes == size {
		return p, false, nil
	}
	// A publisher can replace a versioned file too. Keep the old release row
	// immutable while giving the replacement a distinct identity in our catalog.
	if (p.Version == version || strings.HasPrefix(p.Version, version+"-revision-")) && p.SHA256 != hash {
		version += "-revision-" + hash[:12]
	}
	p.Version, p.URL, p.SHA256, p.Bytes = version, asset.URL, hash, size
	p.VerifiedAt = time.Now().UTC().Format(time.RFC3339)
	if err := p.Validate(); err != nil {
		return p, false, err
	}
	return p, true, nil
}

func releaseJSON(ctx context.Context, client *http.Client, endpoint string, result any) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return fmt.Errorf("invalid official release endpoint")
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", "NCade-Catalog-API")
	noRedirect := *client
	noRedirect.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	response, err := noRedirect.Do(request)
	if err != nil {
		return fmt.Errorf("official release lookup failed")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("official release lookup returned HTTP %d", response.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, 1024*1024+1))
	if err != nil || len(data) > 1024*1024 || json.Unmarshal(data, result) != nil {
		return fmt.Errorf("invalid official release metadata")
	}
	return nil
}

func hashEmulatorRelease(ctx context.Context, client *http.Client, source string, expected int64) (string, int64, error) {
	if expected < 0 || expected > maxEmulatorBytes {
		return "", 0, fmt.Errorf("upstream package exceeds size limit")
	}
	origin, err := url.Parse(source)
	if err != nil || origin.Scheme != "https" || (origin.Host != "dl.dolphin-emu.org" && origin.Host != "stable.eden-emu.dev") || origin.User != nil || origin.RawQuery != "" || origin.Fragment != "" {
		return "", 0, fmt.Errorf("untrusted release download origin")
	}
	download := *client
	download.CheckRedirect = func(r *http.Request, via []*http.Request) error {
		if len(via) >= 3 || r.URL.Scheme != "https" || r.URL.Host != origin.Host || r.URL.User != nil {
			return fmt.Errorf("untrusted release download redirect")
		}
		return nil
	}
	request, _ := http.NewRequestWithContext(ctx, http.MethodGet, source, nil)
	request.Header.Set("User-Agent", "NCade-Catalog-API")
	response, err := download.Do(request)
	if err != nil {
		return "", 0, fmt.Errorf("official package download failed")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK || response.ContentLength > maxEmulatorBytes || (expected > 0 && response.ContentLength >= 0 && response.ContentLength != expected) {
		return "", 0, fmt.Errorf("official package status or length mismatch")
	}
	hash := sha256.New()
	count, err := io.Copy(hash, io.LimitReader(response.Body, maxEmulatorBytes+1))
	if err != nil || count <= 0 || count > maxEmulatorBytes || (expected > 0 && count != expected) || (response.ContentLength >= 0 && count != response.ContentLength) {
		return "", 0, fmt.Errorf("official package transfer was incomplete or oversized")
	}
	return fmt.Sprintf("%x", hash.Sum(nil)), count, nil
}
