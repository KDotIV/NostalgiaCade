package library

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func verificationFixture(t *testing.T) (*testLibrary, VerifyRequest) {
	t.Helper()
	f := emptyCloudLibrary(t)
	install := packageFixture(t, f, "Dolphin.exe", fakePE())
	if op := submit(t, f, Request{Kind: "emulator_install", Install: &install}); op.State != "completed" {
		t.Fatal(op)
	}
	if op := submit(t, f, Request{Kind: "emulator_prepare", Prepare: &ProfileRequest{ID: "dolphin"}}); op.State != "completed" {
		t.Fatal(op)
	}
	game := entry(t, f, "pinned-game", "original game content")
	game.Metadata.EditionID = "pinned-edition"
	manifest := cloudManifest("pinned-release", "racing", install, game)
	op := applyCloudManifest(t, f, manifest)
	return f, VerifyRequest{Manifest: manifest, OperationID: op.ID}
}

func TestCloudVerifyCompletedResumeRejectsDrift(t *testing.T) {
	for _, scenario := range []string{"valid", "another release", "another operation", "maintenance", "unfinished operation", "package pin", "recorded fingerprint", "edition", "content path", "missing file", "changed size", "missing game", "missing pins"} {
		t.Run(scenario, func(t *testing.T) {
			f, request := verificationFixture(t)
			game := request.Manifest.Games[0]
			managed := filepath.Join(f.setup.Paths.ROMs, contentName(game))
			exec := func(query string, args ...any) {
				t.Helper()
				if _, err := f.db.Exec(query, args...); err != nil {
					t.Fatal(err)
				}
			}
			switch scenario {
			case "valid":
				// Copied imports are usable without the original removable media.
				if err := os.Remove(game.Source.Path); err != nil {
					t.Fatal(err)
				}
			case "another release":
				exec("UPDATE active_suite SET release_id='another-release'")
			case "another operation":
				request.OperationID = "unrelated-operation"
			case "maintenance":
				exec("UPDATE active_suite SET readiness='maintenance'")
			case "unfinished operation":
				exec("UPDATE operations SET state='failed' WHERE id=?", request.OperationID)
			case "package pin":
				exec("UPDATE emulator_packages SET package_sha256=?", strings.Repeat("0", 64))
			case "recorded fingerprint":
				exec("UPDATE local_games SET sha256=?", strings.Repeat("0", 64))
			case "edition":
				metadata := game.Metadata
				metadata.EditionID = "different-edition"
				body, _ := json.Marshal(metadata)
				exec("UPDATE local_games SET metadata_json=?", string(body))
			case "content path":
				exec("UPDATE local_games SET content_path=?", game.Source.Path)
			case "missing file":
				if err := os.Remove(managed); err != nil {
					t.Fatal(err)
				}
			case "changed size":
				write(t, managed, "changed size")
			case "missing game":
				exec("DELETE FROM local_games WHERE scope='suite'")
			case "missing pins":
				request.Manifest.Emulators = nil
			}
			var revisionBefore, revisionAfter, countBefore, countAfter int64
			if err := f.db.QueryRow("SELECT revision FROM active_suite").Scan(&revisionBefore); err != nil {
				t.Fatal(err)
			}
			if err := f.db.QueryRow("SELECT count(*) FROM operations").Scan(&countBefore); err != nil {
				t.Fatal(err)
			}
			result, err := f.m.Verify(context.Background(), request)
			if scenario == "valid" {
				if err != nil || !result.Ready || result.ReleaseID != request.Manifest.ID || result.GameCount != 1 {
					t.Fatalf("ready suite failed verification: %+v %v", result, err)
				}
			} else if err == nil || result.Ready {
				t.Fatalf("changed installation accepted: %+v %v", result, err)
			}
			if err := f.db.QueryRow("SELECT revision FROM active_suite").Scan(&revisionAfter); err != nil {
				t.Fatal(err)
			}
			if err := f.db.QueryRow("SELECT count(*) FROM operations").Scan(&countAfter); err != nil {
				t.Fatal(err)
			}
			if revisionBefore != revisionAfter || countBefore != countAfter {
				t.Fatal("readiness check mutated installation state")
			}
		})
	}
}

func TestCloudVerifyArchiveUsesTransportAndExtractedFingerprints(t *testing.T) {
	f, previous := verificationFixture(t)
	archive := archiveEntry(t, f, "packed.zip", zipFixture(t, tarMember{name: "image.dol", body: "extracted image"}), int64(len("extracted image")))
	manifest := previous.Manifest
	manifest.ID = "archive-release"
	manifest.Games = []Entry{archive}
	op := applyCloudManifest(t, f, manifest)
	request := VerifyRequest{Manifest: manifest, OperationID: op.ID}
	if result, err := f.m.Verify(context.Background(), request); err != nil || !result.Ready {
		t.Fatalf("valid extracted game rejected: %+v %v", result, err)
	}
	request.Manifest.Games[0].SHA256 = strings.Repeat("0", 64)
	if result, err := f.m.Verify(context.Background(), request); err == nil || result.Ready {
		t.Fatal("wrong transport archive accepted by matching extracted image")
	}
}

func TestCloudVerifyStrictReadinessDoesNotUseLegacyNROException(t *testing.T) {
	f := emptyCloudLibrary(t)
	install := packageFixture(t, f, "eden.exe", fakePE())
	install.Package.Slug = "eden"
	install.Package.Executable = "eden.exe"
	if op := submit(t, f, Request{Kind: "emulator_install", Install: &install}); op.State != "completed" {
		t.Fatal(op)
	}
	if op := submit(t, f, Request{Kind: "emulator_prepare", Prepare: &ProfileRequest{ID: "eden"}}); op.State != "completed" {
		t.Fatal(op)
	}
	game := entry(t, f, "homebrew", "unencrypted homebrew")
	game.EmulatorID, game.Filename = "eden", "homebrew.nro"
	manifest := cloudManifest("legacy-nro", "racing", install, game)
	legacy := manifest
	legacy.Emulators = nil
	op := applyCloudManifest(t, f, legacy)
	games, err := f.m.Games(context.Background())
	if err != nil || len(games) != 1 || !games[0].Available {
		t.Fatal("legacy NRO behavior changed", games, err)
	}
	if result, err := f.m.Verify(context.Background(), VerifyRequest{Manifest: manifest, OperationID: op.ID}); err == nil || result.Ready || !strings.Contains(err.Error(), "prerequisites_missing") {
		t.Fatalf("strict cloud readiness accepted missing prerequisites: %+v %v", result, err)
	}
}
