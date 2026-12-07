package library

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"

	"github.com/KdotIV/NostalgiaCade/internal/emucatalog"
)

// Cloud manifests opt into exact package and readiness checks. Check again at
// activation: firmware or executable files can disappear during a long download.
// The core consumes pins only; catalog credentials never enter this contract.
func (m *Manager) validateManifestEmulators(ctx context.Context, manifest Manifest) error {
	if len(manifest.Emulators) == 0 {
		return nil
	}
	required := make(map[string]bool)
	for _, game := range manifest.Games {
		required[game.EmulatorID] = true
	}
	if len(manifest.Emulators) != len(required) {
		return fail("invalid_manifest", "emulator requirements must cover every referenced emulator exactly once")
	}
	seen := make(map[string]bool)
	for _, requirement := range manifest.Emulators {
		if !required[requirement.ID] || seen[requirement.ID] || !supportedAdapter(requirement.ID) ||
			strings.TrimSpace(requirement.Version) == "" || len(requirement.Version) > 100 || !digest.MatchString(requirement.SHA256) {
			return fail("invalid_manifest", "emulator requirements need unique referenced IDs, versions and package SHA-256 values")
		}
		seen[requirement.ID] = true
	}
	for _, requirement := range manifest.Emulators {
		var version, hash, executable, executableHash, body string
		err := m.db.QueryRowContext(ctx, `SELECT version,package_sha256,executable_path,executable_sha256,manifest_json
			FROM emulator_packages WHERE slug=?`, requirement.ID).Scan(&version, &hash, &executable, &executableHash, &body)
		if errors.Is(err, sql.ErrNoRows) {
			return fail("emulator_pin_mismatch", "install the suite's pinned %s package before installing games", requirement.ID)
		}
		if err != nil {
			return err
		}
		var pkg emucatalog.Package
		if json.Unmarshal([]byte(body), &pkg) != nil || pkg.Validate() != nil || pkg.Slug != requirement.ID ||
			version != requirement.Version || hash != requirement.SHA256 || pkg.Version != requirement.Version || pkg.SHA256 != requirement.SHA256 {
			return fail("emulator_pin_mismatch", "installed %s package does not match the suite's pinned release", requirement.ID)
		}
		profile, err := m.profile(ctx, requirement.ID)
		if err != nil {
			return err
		}
		if profile.e.Adapter != requirement.ID || profile.e.Version != requirement.Version || profile.hash != executableHash ||
			!strings.EqualFold(filepath.Clean(profile.e.Executable), filepath.Clean(executable)) {
			return fail("emulator_pin_mismatch", "%s profile no longer uses the suite's pinned package", requirement.ID)
		}
		if err = profile.verifySource(ctx); err != nil {
			return err
		}
		status := profile.status()
		if !status.Ready {
			return fail("prerequisites_missing", "%s: %s", requirement.ID, strings.Join(status.Missing, " "))
		}
	}
	return nil
}
