package database

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"fmt"
	"io/fs"
	"path"
	"sort"
	"strings"
)

const cleanupVersion = "005_catalog_cleanup.sql"

// CleanupCatalog upgrades a manually provisioned foundation without fabricating
// its migration history. Normal, tracked installations use Migrate instead.
func CleanupCatalog(ctx context.Context, db *sql.DB) (MigrationResult, error) {
	var tracked bool
	if err := db.QueryRowContext(ctx, `SELECT to_regclass('public.schema_migrations') IS NOT NULL`).Scan(&tracked); err != nil {
		return MigrationResult{}, err
	}
	if tracked {
		return Migrate(ctx, db, "postgres")
	}
	result := MigrationResult{Applied: []string{}}
	paths, err := fs.Glob(migrations, "migrations/postgres/*.sql")
	if err != nil {
		return result, err
	}
	files := map[string][]byte{}
	hashes := map[string]string{}
	var versions []string
	for _, filename := range paths {
		version := path.Base(filename)
		if version < cleanupVersion {
			continue
		}
		body, err := migrations.ReadFile(filename)
		if err != nil {
			return result, err
		}
		body = []byte(strings.ReplaceAll(string(body), "\r\n", "\n"))
		files[version] = body
		hashes[version] = fmt.Sprintf("%x", sha256.Sum256(body))
		versions = append(versions, version)
	}
	if files[cleanupVersion] == nil {
		return result, fmt.Errorf("private catalog upgrade migrations are unavailable")
	}
	sort.Strings(versions)
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return result, err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(72643001)`); err != nil {
		return result, err
	}
	if _, err = tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS catalog.cleanup_migrations(version TEXT PRIMARY KEY,sha256 TEXT NOT NULL,applied_at TIMESTAMPTZ NOT NULL DEFAULT now()); REVOKE ALL ON catalog.cleanup_migrations FROM PUBLIC`); err != nil {
		return result, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT version,sha256 FROM catalog.cleanup_migrations`)
	if err != nil {
		return result, err
	}
	applied := map[string]bool{}
	for rows.Next() {
		var version, previous string
		if err = rows.Scan(&version, &previous); err != nil {
			rows.Close()
			return result, err
		}
		if hashes[version] == "" || previous != hashes[version] {
			rows.Close()
			return result, fmt.Errorf("unknown or modified catalog cleanup migration")
		}
		applied[version] = true
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return result, err
	}
	missing := false
	for _, version := range versions {
		if !applied[version] {
			missing = true
		} else if missing {
			return result, fmt.Errorf("catalog upgrade history has a gap before %s", version)
		}
	}
	for _, version := range versions {
		if !applied[version] {
			if _, err = tx.ExecContext(ctx, string(files[version])); err != nil {
				return result, err
			}
			if _, err = tx.ExecContext(ctx, `INSERT INTO catalog.cleanup_migrations(version,sha256) VALUES($1,$2)`, version, hashes[version]); err != nil {
				return result, err
			}
			result.Applied = append(result.Applied, version)
		}
		result.Version = version
	}
	return result, tx.Commit()
}
