package library

import (
	"context"
	"os"
	"path/filepath"
	"strings"
)

// Verify confirms that this exact completed switch is still the active, ready
// installation. It is an atomic read against other core mutations, not a full
// content audit: acquisition and launch verify bytes; this bounded IPC checks
// recorded fingerprints, ownership, paths, file sizes and current prerequisites.
// Temporary download capabilities are neither needed nor persisted here.
func (m *Manager) Verify(ctx context.Context, request VerifyRequest) (Verification, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	result := Verification{}
	if err := m.idle(); err != nil {
		return result, err
	}
	manifest := request.Manifest
	if manifest.Version != 1 || !identifier.MatchString(manifest.ID) || len(manifest.Games) < 1 || len(manifest.Games) > 100 || len(manifest.Emulators) == 0 || request.OperationID == "" || len(request.OperationID) > 128 {
		return result, fail("invalid_request", "verification requires a pinned manifest and completed switch operation ID")
	}
	setup, err := m.configured(ctx)
	if err != nil {
		return result, err
	}
	var release, genre, readiness, last string
	if err = m.db.QueryRowContext(ctx, "SELECT COALESCE(release_id,''),COALESCE(genre_id,''),readiness,COALESCE(last_operation_id,'') FROM active_suite WHERE singleton=1").Scan(&release, &genre, &readiness, &last); err != nil {
		return result, err
	}
	if release != manifest.ID || genre != manifest.GenreID || readiness != "ready" || last != request.OperationID {
		return result, fail("suite_not_ready", "the saved switch is no longer the active ready release; choose a new suite installation")
	}
	op, err := m.Operation(ctx, request.OperationID)
	if err != nil {
		return result, err
	}
	if op.Kind != "switch" || op.State != "completed" {
		return result, fail("suite_not_ready", "the saved switch has not completed")
	}
	if err = m.validateManifestEmulators(ctx, manifest); err != nil {
		return result, err
	}
	games, err := m.Games(ctx)
	if err != nil {
		return result, err
	}
	actual := make(map[string]Game)
	for _, game := range games {
		if game.Scope == "suite" {
			actual[game.ID] = game
		}
	}
	if len(actual) != len(manifest.Games) {
		return result, fail("suite_not_ready", "the installed suite game count changed")
	}
	seen := make(map[string]bool)
	for _, entry := range manifest.Games {
		if seen[entry.ID] {
			return result, fail("invalid_manifest", "duplicate game ID")
		}
		seen[entry.ID] = true
		if err = m.validateEntry(ctx, setup, entry, entry.Reference); err != nil {
			return result, err
		}
		game, ok := actual["suite-"+manifest.GenreID+"-"+entry.ID]
		if !ok || !game.Available || game.GenreID != manifest.GenreID || game.EmulatorID != entry.EmulatorID || game.Metadata.EditionID != entry.Metadata.EditionID {
			return result, fail("suite_not_ready", "an installed game differs from its pinned identity or is unavailable")
		}
		expectedPath, expectedHash, expectedBytes := entry.Source.Path, entry.SHA256, entry.Bytes
		expectedOwnership, expectedArtifact := "external", ""
		if entry.Reference {
			if entry.Source.Kind != "local" {
				return result, fail("invalid_source", "referenced suite entries require local files")
			}
		} else {
			artifact, exists, lookupErr := m.managedTarget(ctx, setup, entry)
			if lookupErr != nil {
				return result, lookupErr
			}
			if !exists {
				return result, fail("suite_not_ready", "a pinned managed game is missing")
			}
			expectedOwnership, expectedArtifact = "managed", artifactName(entry)
			expectedPath = filepath.Join(setup.Paths.ROMs, artifact.Path)
			expectedHash, expectedBytes = artifact.Hash, artifact.Bytes
		}
		if game.Ownership != expectedOwnership || game.ArtifactID != expectedArtifact || game.SHA256 != expectedHash || game.Bytes != expectedBytes || !strings.EqualFold(filepath.Clean(game.Path), filepath.Clean(expectedPath)) {
			return result, fail("suite_not_ready", "installed game content differs from the pinned inventory")
		}
		if err = noLinks(expectedPath); err != nil {
			return result, err
		}
		info, statErr := os.Stat(expectedPath)
		if statErr != nil || !info.Mode().IsRegular() || info.Size() != expectedBytes {
			return result, fail("suite_not_ready", "a pinned game file is missing or has changed size")
		}
	}
	return Verification{Ready: true, ReleaseID: release, GameCount: len(actual)}, nil
}
