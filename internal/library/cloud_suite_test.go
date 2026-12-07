package library

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KdotIV/NostalgiaCade/internal/database"
)

func emptyCloudLibrary(t *testing.T) *testLibrary {
	t.Helper()
	base := t.TempDir()
	state := filepath.Join(base, "state")
	if err := os.Mkdir(state, 0700); err != nil {
		t.Fatal(err)
	}
	db, err := database.OpenSQLite(context.Background(), filepath.Join(state, "cabinet.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = database.Migrate(context.Background(), db, "sqlite"); err != nil {
		db.Close()
		t.Fatal(err)
	}
	m, err := New(context.Background(), db, state)
	if err != nil {
		db.Close()
		t.Fatal(err)
	}
	f := &testLibrary{m: m, db: db, base: base}
	t.Cleanup(func() { f.m.Close(); db.Close() })
	f.setup, err = m.Configure(context.Background(), Setup{Root: filepath.Join(base, "station"), DownloadHosts: []string{"approved.example"}})
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func cloudManifest(id, genre string, install EmulatorInstall, games ...Entry) Manifest {
	return Manifest{Version: 1, ID: id, GenreID: genre, Games: games, Emulators: []EmulatorRequirement{
		{ID: install.Package.Slug, Version: install.Package.Version, SHA256: install.Package.SHA256},
	}}
}

func applyCloudManifest(t *testing.T, f *testLibrary, manifest Manifest) Operation {
	t.Helper()
	plan, err := f.m.Plan(context.Background(), manifest)
	if err != nil {
		t.Fatal(err)
	}
	op := submit(t, f, Request{Kind: "switch", Switch: &SwitchRequest{Manifest: manifest, ExpectedRevision: plan.Revision}})
	if op.State != "completed" {
		t.Fatal(op)
	}
	return op
}

func TestCloudFreshStationAndRemoveFirstSwitch(t *testing.T) {
	f := emptyCloudLibrary(t)
	install := packageFixture(t, f, "Dolphin.exe", fakePE())
	archivePath := install.ArchivePath
	archive, err := os.ReadFile(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	install.ArchivePath = ""
	first := downloadable(entry(t, f, "first", "first game"))
	first.Source.URL = "https://approved.example/first.dol?ticket=synthetic-first"
	next := downloadable(entry(t, f, "next", "next game"))
	next.Source.URL = "https://approved.example/next.dol?ticket=synthetic-next"
	packageRequests, gameRequests := 0, 0
	f.m.httpClient = &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("Authorization") != "" {
			t.Error("operator credential reached the core downloader")
		}
		var payload []byte
		switch r.URL.String() {
		case install.Package.URL:
			packageRequests++
			payload = archive
		case first.Source.URL:
			gameRequests++
			payload = []byte("first game")
		case next.Source.URL:
			gameRequests++
			if _, err := os.Stat(filepath.Join(f.setup.Paths.ROMs, contentName(first))); !os.IsNotExist(err) {
				t.Error("cloud replacement downloaded before old managed game removal")
			}
			payload = []byte("next game")
		default:
			t.Errorf("unexpected fixture download host/path: %s%s", r.URL.Host, r.URL.Path)
		}
		return &http.Response{StatusCode: http.StatusOK, ContentLength: int64(len(payload)), Body: io.NopCloser(bytes.NewReader(payload))}, nil
	})}
	if op := submit(t, f, Request{Kind: "emulator_install", Install: &install}); op.State != "completed" {
		t.Fatal(op)
	}
	if op := submit(t, f, Request{Kind: "emulator_prepare", Prepare: &ProfileRequest{ID: "dolphin"}}); op.State != "completed" {
		t.Fatal(op)
	}
	applyCloudManifest(t, f, cloudManifest("release-one", "racing", install, first))
	games, err := f.m.Games(context.Background())
	if err != nil || len(games) != 1 || !games[0].Available {
		t.Fatalf("fresh station did not become playable: %+v %v", games, err)
	}
	external := entry(t, f, "external", "operator owned game")
	if op := submit(t, f, Request{Kind: "import", Import: &ImportRequest{Entry: external, GenreID: "platform", Reference: true}}); op.State != "completed" {
		t.Fatal(op)
	}
	for _, root := range []string{f.setup.Paths.Saves, f.setup.Paths.Settings, f.setup.Paths.Firmware, f.setup.Paths.Emulators} {
		write(t, filepath.Join(root, "keep.txt"), "operator data")
	}
	// Repeating the exact package verifies its receipt without another download.
	if op := submit(t, f, Request{Kind: "emulator_install", Install: &install}); op.State != "completed" {
		t.Fatal(op)
	}
	applyCloudManifest(t, f, cloudManifest("release-two", "fighting", install, next))
	if packageRequests != 1 || gameRequests != 2 {
		t.Fatalf("unexpected acquisitions: packages=%d games=%d", packageRequests, gameRequests)
	}
	for _, root := range []string{f.setup.Paths.Saves, f.setup.Paths.Settings, f.setup.Paths.Firmware, f.setup.Paths.Emulators} {
		if body, err := os.ReadFile(filepath.Join(root, "keep.txt")); err != nil || string(body) != "operator data" {
			t.Fatalf("persistent data changed: %s %v", root, err)
		}
	}
	for _, source := range []string{external.Source.Path, archivePath, filepath.Join(f.base, "first.dol"), filepath.Join(f.base, "next.dol")} {
		if _, err := os.Stat(source); err != nil {
			t.Fatalf("source file was removed: %s %v", source, err)
		}
	}
	// A restarted core needs neither API credentials nor a live download client.
	f.m.Close()
	f.m, err = New(context.Background(), f.db, filepath.Join(f.base, "state"))
	if err != nil {
		t.Fatal(err)
	}
	games, err = f.m.Games(context.Background())
	if err != nil || len(games) != 2 {
		t.Fatalf("unexpected retained games: %+v %v", games, err)
	}
	for _, game := range games {
		if !game.Available {
			t.Fatalf("offline game unavailable: %+v", game)
		}
	}
	var release, readiness string
	if err = f.db.QueryRow("SELECT release_id,readiness FROM active_suite").Scan(&release, &readiness); err != nil || release != "release-two" || readiness != "ready" {
		t.Fatalf("wrong active suite: %s %s %v", release, readiness, err)
	}
}

func TestCloudPrerequisitesBlockBeforeRemoval(t *testing.T) {
	for _, scenario := range []string{"wrong hash", "wrong version", "changed package metadata", "manual profile", "missing firmware"} {
		t.Run(scenario, func(t *testing.T) {
			f := fixture(t)
			old := entry(t, f, "old", "retain old game")
			switchTo(t, f, "racing", old)
			install := packageFixture(t, f, "Dolphin.exe", fakePE())
			if scenario == "missing firmware" {
				install.Package.Slug = "pcsx2"
			}
			if op := submit(t, f, Request{Kind: "emulator_install", Install: &install}); op.State != "completed" {
				t.Fatal(op)
			}
			if op := submit(t, f, Request{Kind: "emulator_prepare", Prepare: &ProfileRequest{ID: install.Package.Slug}}); op.State != "completed" {
				t.Fatal(op)
			}
			next := entry(t, f, "next", "next game")
			next.EmulatorID = install.Package.Slug
			next.Filename = "next.iso"
			manifest := cloudManifest("cloud-next", "fighting", install, next)
			wantCode := "emulator_pin_mismatch"
			switch scenario {
			case "wrong hash":
				manifest.Emulators[0].SHA256 = strings.Repeat("0", 64)
			case "wrong version":
				manifest.Emulators[0].Version = "different-release"
			case "changed package metadata":
				changed := install.Package
				changed.Version = "different-release"
				body, _ := json.Marshal(changed)
				if _, err := f.db.Exec("UPDATE emulator_packages SET manifest_json=?", string(body)); err != nil {
					t.Fatal(err)
				}
			case "manual profile":
				manual := filepath.Join(f.setup.Paths.Emulators, "manual.exe")
				if err := os.WriteFile(manual, fakePE(), 0600); err != nil {
					t.Fatal(err)
				}
				if _, err := f.m.RegisterEmulator(context.Background(), Emulator{ID: "dolphin", Adapter: "dolphin", Executable: manual, Version: install.Package.Version}); err != nil {
					t.Fatal(err)
				}
			case "missing firmware":
				wantCode = "prerequisites_missing"
			}
			if _, err := f.m.Plan(context.Background(), manifest); err == nil || !strings.Contains(err.Error(), wantCode) {
				t.Fatalf("plan accepted invalid prerequisites: %v", err)
			}
			var revision int64
			if err := f.db.QueryRow("SELECT revision FROM active_suite").Scan(&revision); err != nil {
				t.Fatal(err)
			}
			// Bypassing the UI plan still cannot bypass the worker's preflight.
			op := submit(t, f, Request{Kind: "switch", Switch: &SwitchRequest{Manifest: manifest, ExpectedRevision: revision}})
			if op.State != "failed" || !strings.Contains(op.Error, wantCode) {
				t.Fatal(op)
			}
			if body, err := os.ReadFile(filepath.Join(f.setup.Paths.ROMs, contentName(old))); err != nil || string(body) != "retain old game" {
				t.Fatalf("old game changed before valid prerequisites: %v", err)
			}
			var readiness string
			var removals int
			if err := f.db.QueryRow("SELECT readiness FROM active_suite").Scan(&readiness); err != nil || readiness != "ready" {
				t.Fatalf("preflight invalidated prior suite: %s %v", readiness, err)
			}
			if err := f.db.QueryRow("SELECT count(*) FROM operation_steps WHERE operation_id=? AND state='removing_old'", op.ID).Scan(&removals); err != nil || removals != 0 {
				t.Fatalf("destructive phase began: %d %v", removals, err)
			}
		})
	}
}

func TestCloudRequirementCoverageIsExact(t *testing.T) {
	f := fixture(t)
	install := packageFixture(t, f, "Dolphin.exe", fakePE())
	game := entry(t, f, "game", "game data")
	base := cloudManifest("cloud", "racing", install, game)
	for _, scenario := range []string{"duplicate", "missing emulator", "unreferenced", "invalid digest"} {
		t.Run(scenario, func(t *testing.T) {
			manifest := base
			manifest.Emulators = append([]EmulatorRequirement(nil), base.Emulators...)
			switch scenario {
			case "duplicate":
				manifest.Emulators = append(manifest.Emulators, manifest.Emulators[0])
			case "missing emulator":
				other := game
				other.ID, other.EmulatorID = "second", "pcsx2"
				manifest.Games = append([]Entry{game}, other)
			case "unreferenced":
				manifest.Emulators[0].ID = "pcsx2"
			case "invalid digest":
				manifest.Emulators[0].SHA256 = "invalid"
			}
			if _, err := f.m.Plan(context.Background(), manifest); err == nil || !strings.Contains(err.Error(), "invalid_manifest") {
				t.Fatalf("invalid requirements accepted: %v", err)
			}
		})
	}
	base.Emulators = nil
	if _, err := f.m.Plan(context.Background(), base); err != nil {
		t.Fatalf("legacy manifest compatibility lost: %v", err)
	}
}

func TestCloudActivationRechecksFirmwareAndRetryReusesContent(t *testing.T) {
	f := fixture(t)
	old := entry(t, f, "old", "previous game")
	switchTo(t, f, "racing", old)
	install := packageFixture(t, f, "Dolphin.exe", fakePE())
	install.Package.Slug = "pcsx2"
	if op := submit(t, f, Request{Kind: "emulator_install", Install: &install}); op.State != "completed" {
		t.Fatal(op)
	}
	if op := submit(t, f, Request{Kind: "emulator_prepare", Prepare: &ProfileRequest{ID: "pcsx2"}}); op.State != "completed" {
		t.Fatal(op)
	}
	biosSource := filepath.Join(f.base, "supplied-bios.bin")
	if err := os.WriteFile(biosSource, make([]byte, 4*1024*1024), 0600); err != nil {
		t.Fatal(err)
	}
	firmware := FirmwareRequest{ID: "pcsx2", Kind: "bios", Path: biosSource}
	if op := submit(t, f, Request{Kind: "firmware_import", Firmware: &firmware}); op.State != "completed" {
		t.Fatal(op)
	}
	next := downloadable(entry(t, f, "next", "downloaded PS2 image"))
	next.EmulatorID, next.Filename = "pcsx2", "next.iso"
	manifest := cloudManifest("cloud-next", "fighting", install, next)
	plan, err := f.m.Plan(context.Background(), manifest)
	if err != nil {
		t.Fatal(err)
	}
	requests := 0
	f.m.httpClient = &http.Client{Transport: transportFunc(func(*http.Request) (*http.Response, error) {
		requests++
		// Simulate a prerequisite disappearing after destructive work has begun.
		if err := os.Remove(filepath.Join(f.setup.Paths.Firmware, "pcsx2", "bios", "bios.bin")); err != nil {
			t.Error(err)
		}
		return &http.Response{StatusCode: http.StatusOK, ContentLength: next.Bytes, Body: io.NopCloser(strings.NewReader("downloaded PS2 image"))}, nil
	})}
	op := submit(t, f, Request{Kind: "switch", Switch: &SwitchRequest{Manifest: manifest, ExpectedRevision: plan.Revision}})
	if op.State != "failed" || !strings.Contains(op.Error, "prerequisites_missing") {
		t.Fatal(op)
	}
	var readiness string
	if err = f.db.QueryRow("SELECT readiness FROM active_suite").Scan(&readiness); err != nil || readiness != "maintenance" {
		t.Fatalf("incomplete station became ready: %s %v", readiness, err)
	}
	if games, err := f.m.Games(context.Background()); err != nil || len(games) != 0 {
		t.Fatalf("incomplete games were activated: %+v %v", games, err)
	}
	if restored := submit(t, f, Request{Kind: "firmware_import", Firmware: &firmware}); restored.State != "completed" {
		t.Fatal(restored)
	}
	op, err = f.m.Retry(context.Background(), op.ID)
	if err != nil {
		t.Fatal(err)
	}
	if op = waitOperation(t, f.m, op); op.State != "completed" {
		t.Fatal(op)
	}
	if requests != 1 {
		t.Fatalf("verified content downloaded again on retry: %d", requests)
	}
	if games, err := f.m.Games(context.Background()); err != nil || len(games) != 1 || !games[0].Available {
		t.Fatalf("repaired station not ready: %+v %v", games, err)
	}
}
