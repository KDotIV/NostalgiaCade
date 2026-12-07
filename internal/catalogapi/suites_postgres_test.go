package catalogapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/KdotIV/NostalgiaCade/internal/database"
	"github.com/KdotIV/NostalgiaCade/internal/emucatalog"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// This test is opt-in and rejects non-disposable/non-loopback databases. All
// records and payload metadata are synthetic; there is no Drive/vendor request.
func TestPostgresSuitePublication(t *testing.T) {
	dsn := os.Getenv("NCADE_TEST_POSTGRES_DSN")
	if dsn == "" || os.Getenv("NCADE_TEST_CATALOG") != "1" {
		t.Skip("isolated PostgreSQL required")
	}
	config, err := pgx.ParseConfig(dsn)
	if err != nil || !strings.HasPrefix(config.Database, "ncade_test_") || (config.Host != "127.0.0.1" && config.Host != "localhost") {
		t.Fatal("disposable loopback database required")
	}
	ctx := context.Background()
	db, err := database.OpenPostgres(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = database.Migrate(ctx, db, "postgres"); err != nil {
		t.Fatal(err)
	}
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.ExecContext(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	query := func(query string, args ...any) *sql.Row { return db.QueryRowContext(ctx, query, args...) }
	key := strings.Repeat("suite-test-signing", 3)
	var pkg emucatalog.Package
	for _, p := range emucatalog.Builtin().Packages {
		if p.Slug == "dolphin" {
			pkg = p
		}
	}
	pkg.Version = "alpha-test-" + uuid.NewString()
	pkg.SHA256 = randomTestDigest()
	pkg.Bytes = 1024
	if err = emucatalog.Publish(ctx, db, emucatalog.Catalog{Version: 1, Packages: []emucatalog.Package{pkg}}, "synthetic-suite-publisher"); err != nil {
		t.Fatal(err)
	}
	var emulatorRelease, platformID string
	if err = query(`SELECT r.id FROM catalog.emulator_releases r JOIN catalog.emulators e ON e.id=r.emulator_id WHERE e.slug='dolphin' AND r.upstream_version=$1`, pkg.Version).Scan(&emulatorRelease); err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO catalog.platforms(id,slug,name,category) VALUES($1,'gamecube','GameCube','console') ON CONFLICT(slug) DO NOTHING`, uuid.NewString())
	if err = query(`SELECT id FROM catalog.platforms WHERE slug='gamecube'`).Scan(&platformID); err != nil {
		t.Fatal(err)
	}
	genre := "alpha-" + uuid.NewString()[:8]
	suiteID := uuid.NewString()
	exec(`INSERT INTO catalog.genres(id,name,display_order,target_entries) VALUES($1,'Synthetic suite genre',100,20)`, genre)
	exec(`INSERT INTO catalog.suites(id,genre_id,name) VALUES($1,$2,'Synthetic published suite')`, suiteID, genre)
	editions, gameIDs := []string{}, []string{}
	for _, name := range []string{"download", "import"} {
		gameID, editionID := uuid.NewString(), uuid.NewString()
		gameIDs = append(gameIDs, gameID)
		editions = append(editions, editionID)
		exec(`INSERT INTO catalog.games(id,title,release_year,players_min,players_max,created_by_subject) VALUES($1,$2,2001,1,2,'synthetic')`, gameID, "Synthetic "+name)
		exec(`INSERT INTO catalog.game_genres(game_id,genre_id) VALUES($1,$2)`, gameID, genre)
		exec(`INSERT INTO catalog.game_editions(id,game_id,platform_id,region,revision,game_key,emulator_slug,metadata) VALUES($1,$2,$3,'test','1',$4,'dolphin',$5)`, editionID, gameID, platformID, "alpha-"+uuid.NewString()[:8], `{"presentation":{"releaseDate":"2001-01-02","editionId":"untrusted-presentation-identity"}}`)
	}
	version := 0
	newRelease := func(includeImport bool) string {
		t.Helper()
		version++
		id := uuid.NewString()
		exec(`INSERT INTO catalog.suite_releases(id,suite_id,version,status,created_by_subject) VALUES($1,$2,$3,'draft','synthetic')`, id, suiteID, version)
		limit := 1
		if includeImport {
			limit = 2
		}
		for i, editionID := range editions[:limit] {
			exec(`INSERT INTO catalog.suite_games(release_id,edition_id,emulator_release_id,display_order) VALUES($1,$2,$3,$4)`, id, editionID, emulatorRelease, i+1)
		}
		return id
	}
	artifactID, sourceID, checksum := uuid.NewString(), uuid.NewString(), randomTestDigest()
	exec(`INSERT INTO catalog.artifacts(id,kind,sha256,download_bytes,installed_bytes,format,permission_status,created_by_subject) VALUES($1,'game',$2,1024,1024,'iso','approved','synthetic')`, artifactID, checksum)
	exec(`INSERT INTO catalog.artifact_sources(id,artifact_id,mode,source_url) VALUES($1,$2,'authorized_url','https://drive.google.com/file/d/file_123456789/view')`, sourceID, artifactID)
	exec(`INSERT INTO catalog.game_edition_artifacts(edition_id,artifact_id,role,filename,reference_only) VALUES($1,$2,'game','game.iso',false)`, editions[0], artifactID)
	store := Store{DB: db}
	releaseID := newRelease(true)
	exec(`UPDATE catalog.suites SET selected_release_id=$2 WHERE id=$1`, suiteID, releaseID)
	if _, err = store.SuitePlan(ctx, releaseID); !errors.Is(err, ErrCatalogConflict) {
		t.Fatal("draft plan accepted", err)
	}
	published, err := store.PublishSuite(ctx, releaseID, key, "synthetic-publisher")
	if err != nil {
		t.Fatal(err)
	}
	if err = published.Validate(); err != nil {
		t.Fatal(err)
	}
	if len(published.Plan.Games) != 2 || len(published.Plan.Emulators) != 1 || published.Plan.Games[0].Source.Kind != "ticket" || published.Plan.Games[0].Source.ProviderFileID != "file_123456789" || published.Plan.Games[1].Source.Kind != "import" || published.Plan.Summary().ImportCount != 1 {
		t.Fatal("publication dropped entries or drifted pinned content")
	}
	if published.Plan.Games[0].Metadata.EditionID != editions[0] || published.Plan.Games[0].Metadata.ReleaseDate != "2001-01-02" {
		t.Fatal("edition identity/presentation freeze failed")
	}
	again, err := store.PublishSuite(ctx, releaseID, strings.Repeat("rotated-test-key", 4), "other-publisher")
	if err != nil || again.SHA256 != published.SHA256 || again.Signature != published.Signature {
		t.Fatal("published release was not idempotent across key rotation", err)
	}
	listed, err := store.InstallableSuites(ctx)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, s := range listed {
		if s.ReleaseID == releaseID {
			found = true
		}
	}
	if !found {
		t.Fatal("published selected release was omitted")
	}
	// Later catalog edits cannot silently change the signed plan.
	exec(`UPDATE catalog.games SET title='Changed after publication' WHERE id=$1`, gameIDs[0])
	frozen, err := store.SuitePlan(ctx, releaseID)
	if err != nil || frozen.SHA256 != published.SHA256 || frozen.Plan.Games[0].Title != "Synthetic download" {
		t.Fatal("mutable title changed published plan", err)
	}
	for _, tc := range []struct {
		name, change, restore string
		args                  []any
	}{
		{"permission", `UPDATE catalog.artifacts SET permission_status='unreviewed' WHERE id=$1`, `UPDATE catalog.artifacts SET permission_status='approved' WHERE id=$1`, []any{artifactID}},
		{"size", `UPDATE catalog.artifacts SET download_bytes=2048 WHERE id=$1`, `UPDATE catalog.artifacts SET download_bytes=1024 WHERE id=$1`, []any{artifactID}},
		{"source", `UPDATE catalog.artifact_sources SET source_url='https://drive.google.com/file/d/file_changed123/view' WHERE id=$1`, `UPDATE catalog.artifact_sources SET source_url='https://drive.google.com/file/d/file_123456789/view' WHERE id=$1`, []any{sourceID}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			exec(tc.change, tc.args...)
			defer exec(tc.restore, tc.args...)
			if _, err := store.SuitePlan(ctx, releaseID); !errors.Is(err, ErrCatalogConflict) {
				t.Fatal("changed frozen artifact accepted", err)
			}
			list, err := store.InstallableSuites(ctx)
			if err != nil {
				t.Fatal(err)
			}
			for _, s := range list {
				if s.ReleaseID == releaseID {
					t.Fatal("ineligible suite still advertised")
				}
			}
		})
	}
	exec(`UPDATE catalog.suite_releases SET status='withdrawn' WHERE id=$1`, releaseID)
	if _, err = store.SuitePlan(ctx, releaseID); !errors.Is(err, ErrCatalogConflict) {
		t.Fatal("withdrawn release accepted", err)
	}
	exec(`UPDATE catalog.suite_releases SET status='published' WHERE id=$1`, releaseID)
	// An exact older ID remains usable when the selected release changes.
	next := newRelease(false)
	exec(`UPDATE catalog.suites SET selected_release_id=$2 WHERE id=$1`, suiteID, next)
	if _, err = store.SuitePlan(ctx, releaseID); err != nil {
		t.Fatal("selection drift broke pinned release resume", err)
	}
	secondArtifact := uuid.NewString()
	exec(`INSERT INTO catalog.artifacts(id,kind,sha256,download_bytes,installed_bytes,format,permission_status) VALUES($1,'game',$2,1024,1024,'iso','approved')`, secondArtifact, randomTestDigest())
	exec(`INSERT INTO catalog.artifact_sources(id,artifact_id,mode,source_url) VALUES($1,$2,'authorized_url','https://games.example.org/other.iso')`, uuid.NewString(), secondArtifact)
	exec(`INSERT INTO catalog.game_edition_artifacts(edition_id,artifact_id,role,filename,reference_only) VALUES($1,$2,'game','other.iso',false)`, editions[0], secondArtifact)
	if _, err = store.PublishSuite(ctx, next, key, "synthetic"); !errors.Is(err, ErrCatalogConflict) {
		t.Fatal("ambiguous artifact silently selected", err)
	}
	var status string
	if err = query(`SELECT status FROM catalog.suite_releases WHERE id=$1`, next).Scan(&status); err != nil || status != "draft" {
		t.Fatal("failed publication changed status", err)
	}
	exec(`DELETE FROM catalog.game_edition_artifacts WHERE edition_id=$1 AND artifact_id=$2`, editions[0], secondArtifact)
	exec(`DELETE FROM catalog.game_genres WHERE game_id=$1 AND genre_id=$2`, gameIDs[0], genre)
	if _, err = store.PublishSuite(ctx, next, key, "synthetic"); !errors.Is(err, ErrCatalogConflict) {
		t.Fatal("cross-genre entry was silently omitted", err)
	}
	exec(`INSERT INTO catalog.game_genres(game_id,genre_id) VALUES($1,$2)`, gameIDs[0], genre)
	// Corrupting only the stored plan cannot forge its digest/signature.
	var raw []byte
	if err = query(`SELECT manifest FROM catalog.suite_releases WHERE id=$1`, releaseID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	tampered := published
	tampered.Plan.Name = "Tampered suite"
	body, _ := json.Marshal(tampered)
	exec(`UPDATE catalog.suite_releases SET manifest=$2 WHERE id=$1`, releaseID, string(body))
	if _, err = store.SuitePlan(ctx, releaseID); !errors.Is(err, ErrCatalogConflict) {
		t.Fatal("tampered signed plan accepted", err)
	}
	exec(`UPDATE catalog.suite_releases SET manifest=$2 WHERE id=$1`, releaseID, string(raw))
}

func randomTestDigest() string { return strings.ReplaceAll(uuid.NewString()+uuid.NewString(), "-", "") }
