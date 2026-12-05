package catalogapi

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/KdotIV/NostalgiaCade/internal/emucatalog"
)

type releaseTransport func(*http.Request) (*http.Response, error)

func (f releaseTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// All values and archive bodies are synthetic; unit/DB tests never call vendors.
func releaseFixtures() map[string]any {
	asset := func(name, url string, id int, checksum string) map[string]any {
		return map[string]any{"id": id, "name": name, "browser_download_url": url, "digest": checksum, "size": 1024, "updated_at": "2026-12-05T01:00:00Z"}
	}
	release := func(tag, name string, a map[string]any) map[string]any {
		return map[string]any{"tag_name": tag, "name": name, "assets": []any{a}}
	}
	eden := asset("Eden-Windows-v0.3.0-amd64-clang-pgo.zip", "https://stable.eden-emu.dev/v0.3.0/Eden-Windows-v0.3.0-amd64-clang-pgo.zip", 127, "")
	eden["size"] = 0 // Forgejo external assets report zero, not the transfer length.
	return map[string]any{
		"https://api.github.com/repos/stenzek/duckstation/releases/tags/latest": release("latest", "Stable Release", asset("duckstation-windows-x64-release.zip", "https://github.com/stenzek/duckstation/releases/download/latest/duckstation-windows-x64-release.zip", 123, "sha256:"+strings.Repeat("b", 64))),
		"https://api.github.com/repos/PCSX2/pcsx2/releases/latest":              release("v2.9.0", "v2.9.0", asset("pcsx2-v2.9.0-windows-x64-Qt.7z", "https://github.com/PCSX2/pcsx2/releases/download/v2.9.0/pcsx2-v2.9.0-windows-x64-Qt.7z", 124, "sha256:"+strings.Repeat("c", 64))),
		"https://api.github.com/repos/RPCS3/rpcs3-binaries-win/releases/latest": release("build-"+strings.Repeat("e", 40), "0.0.44-20691", asset("rpcs3-v0.0.44-20691-eeeeeeee_win64_msvc.7z", "https://github.com/RPCS3/rpcs3-binaries-win/releases/download/build-"+strings.Repeat("e", 40)+"/rpcs3-v0.0.44-20691-eeeeeeee_win64_msvc.7z", 125, "sha256:"+strings.Repeat("d", 64))),
		"https://git.eden-emu.dev/api/v1/repos/eden-emu/eden/releases/latest":   release("v0.3.0", "Eden v0.3.0", eden),
		"https://dolphin-emu.org/update/latest/beta":                            map[string]any{"shortrev": "2612", "artifacts": []any{map[string]any{"system": "Windows arm64", "url": "https://dl.dolphin-emu.org/releases/2612/dolphin-2612-arm64.7z"}, map[string]any{"system": "Windows x64", "url": "https://dl.dolphin-emu.org/releases/2612/dolphin-2612-x64.7z"}}},
	}
}

func releaseFixtureClient(t *testing.T, fixtures map[string]any, observe func(string)) *http.Client {
	t.Helper()
	return &http.Client{Transport: releaseTransport(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("Authorization") != "" {
			t.Error("admin credential sent to vendor")
		}
		if observe != nil {
			observe(r.URL.String())
		}
		body, ok := fixtures[r.URL.String()]
		if ok {
			b, err := json.Marshal(body)
			if err != nil {
				return nil, err
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(b)))}, nil
		}
		if r.URL.Host == "dl.dolphin-emu.org" || r.URL.Host == "stable.eden-emu.dev" {
			data := "synthetic archive: " + r.URL.String()
			return &http.Response{StatusCode: 200, ContentLength: int64(len(data)), Body: io.NopCloser(strings.NewReader(data))}, nil
		}
		return nil, fmt.Errorf("unexpected fixture URL")
	})}
}

func TestAllEmulatorReleaseProviders(t *testing.T) {
	var mu sync.Mutex
	calls := map[string]int{}
	client := releaseFixtureClient(t, releaseFixtures(), func(url string) { mu.Lock(); defer mu.Unlock(); calls[url]++ })
	updated, err := refreshEmulators(context.Background(), emucatalog.Builtin(), client)
	if err != nil || len(updated.Packages) != 5 {
		t.Fatal(updated, err)
	}
	expected := map[string]string{"duckstation": "rolling-20261205-010000-123", "pcsx2": "v2.9.0", "rpcs3": "0.0.44-20691", "dolphin": "2612", "eden": "v0.3.0"}
	for _, p := range updated.Packages {
		if p.Version != expected[p.Slug] {
			t.Fatal(p.Slug, p.Version)
		}
		if p.Slug == "dolphin" || p.Slug == "eden" {
			data := "synthetic archive: " + p.URL
			if p.SHA256 != fmt.Sprintf("%x", sha256.Sum256([]byte(data))) || p.Bytes != int64(len(data)) {
				t.Fatal("server hash/size not measured", p.Slug)
			}
		}
	}
	again, err := refreshEmulators(context.Background(), updated, client)
	if err != nil || len(again.Packages) != 0 {
		t.Fatal("unchanged releases republished", err)
	}
	for _, p := range updated.Packages {
		if (p.Slug == "dolphin" || p.Slug == "eden") && calls[p.URL] != 1 {
			t.Fatal("unchanged archive downloaded again", p.Slug)
		}
	}
	if len(calls) != 7 {
		t.Fatal("unexpected provider requests", calls)
	}
}

func TestReleaseProviderRejectsIncompleteOrUnexpectedMetadata(t *testing.T) {
	const pcsx = "https://api.github.com/repos/PCSX2/pcsx2/releases/latest"
	const eden = "https://git.eden-emu.dev/api/v1/repos/eden-emu/eden/releases/latest"
	for _, tc := range []struct {
		name, endpoint string
		change         func(map[string]any)
	}{
		{"prerelease", pcsx, func(r map[string]any) { r["prerelease"] = true }},
		{"draft", eden, func(r map[string]any) { r["draft"] = true }},
		{"no asset", pcsx, func(r map[string]any) { r["assets"] = []any{} }},
		{"duplicate", pcsx, func(r map[string]any) { a := r["assets"].([]any); r["assets"] = append(a, a[0]) }},
		{"wrong architecture", pcsx, func(r map[string]any) {
			r["assets"].([]any)[0].(map[string]any)["name"] = "pcsx2-v2.9.0-windows-arm64-Qt.7z"
		}},
		{"foreign host", pcsx, func(r map[string]any) {
			r["assets"].([]any)[0].(map[string]any)["browser_download_url"] = "https://evil.example/file.7z"
		}},
		{"missing GitHub digest", pcsx, func(r map[string]any) { delete(r["assets"].([]any)[0].(map[string]any), "digest") }},
		{"bad digest", pcsx, func(r map[string]any) { r["assets"].([]any)[0].(map[string]any)["digest"] = "sha256:bad" }},
		{"oversized", pcsx, func(r map[string]any) { r["assets"].([]any)[0].(map[string]any)["size"] = maxEmulatorBytes + 1 }},
		{"unexpected Eden variant", eden, func(r map[string]any) {
			r["assets"].([]any)[0].(map[string]any)["name"] = "Eden-Windows-v0.3.0-amd64-gcc-standard.zip"
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixtures := releaseFixtures()
			tc.change(fixtures[tc.endpoint].(map[string]any))
			result, err := refreshEmulators(context.Background(), emucatalog.Builtin(), releaseFixtureClient(t, fixtures, nil))
			if err == nil || len(result.Packages) != 0 {
				t.Fatal("accepted partial/invalid catalog", result, err)
			}
		})
	}
}

func TestReleaseTransferLimitsAndOrigin(t *testing.T) {
	for _, tc := range []struct {
		name             string
		status           int
		length, expected int64
		body             string
	}{
		{"status", 404, 3, 0, "bad"}, {"truncated", 200, 100, 0, "small"}, {"declared length", 200, 5, 10, "small"}, {"empty", 200, 0, 0, ""}, {"oversized header", 200, maxEmulatorBytes + 1, 0, "small"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &http.Client{Transport: releaseTransport(func(*http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: tc.status, ContentLength: tc.length, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
			})}
			if _, _, err := hashEmulatorRelease(context.Background(), client, "https://stable.eden-emu.dev/release.zip", tc.expected); err == nil {
				t.Fatal("invalid transfer accepted")
			}
		})
	}
	client := &http.Client{Transport: releaseTransport(func(*http.Request) (*http.Response, error) {
		t.Error("untrusted origin requested")
		return nil, fmt.Errorf("unexpected request")
	})}
	for _, source := range []string{"http://stable.eden-emu.dev/file.zip", "https://evil.example/file.zip", "https://user:secret@dl.dolphin-emu.org/file.zip"} {
		if _, _, err := hashEmulatorRelease(context.Background(), client, source, 0); err == nil {
			t.Fatal("untrusted source accepted")
		}
	}
	redirectClient := &http.Client{Transport: releaseTransport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 302, Header: http.Header{"Location": []string{"https://evil.example/file.zip"}}, Body: io.NopCloser(strings.NewReader(""))}, nil
	})}
	if _, _, err := hashEmulatorRelease(context.Background(), redirectClient, "https://dl.dolphin-emu.org/release.7z", 0); err == nil {
		t.Fatal("foreign redirect accepted")
	}
}

func TestWaitingForEmulatorRefreshCanBeCanceled(t *testing.T) {
	catalog := &emulatorCatalog{running: make(chan struct{})}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	if _, err := catalog.get(ctx, true); err != context.DeadlineExceeded {
		t.Fatal(err)
	}
}

func TestLiveOfficialEmulatorFeeds(t *testing.T) {
	if os.Getenv("NCADE_TEST_UPSTREAM") != "1" {
		t.Skip("explicit live upstream verification only")
	}
	catalog := emucatalog.Builtin()
	for i := range catalog.Packages {
		if catalog.Packages[i].Slug == "dolphin" || catalog.Packages[i].Slug == "eden" {
			// Force checksum measurement even if the checked-in bootstrap points
			// at today's version; no database or cabinet is modified by this test.
			catalog.Packages[i].URL += ".previous"
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), emulatorRefreshTimeout)
	defer cancel()
	updated, err := refreshEmulators(ctx, catalog, &http.Client{Timeout: 90 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	for _, old := range catalog.Packages {
		p := old
		for _, candidate := range updated.Packages {
			if candidate.Slug == old.Slug {
				p = candidate
			}
		}
		if strings.HasSuffix(p.URL, ".previous") {
			t.Fatal("live release was not resolved", p.Slug)
		}
		t.Logf("%s: %s / %d bytes / %s", p.Slug, p.Version, p.Bytes, p.SHA256)
	}
}
