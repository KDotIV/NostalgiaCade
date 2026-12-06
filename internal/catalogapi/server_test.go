package catalogapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/KdotIV/NostalgiaCade/internal/database"
	"github.com/KdotIV/NostalgiaCade/internal/emucatalog"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const testToken = "test-only-admin-token-12345678901234567890"

func TestOperatorAccessIsLimitedToCatalogAndDownloadTickets(t *testing.T) {
	operator := strings.Repeat("o", 64)
	s := &downloadStore{artifact: Artifact{ID: "00000000-0000-0000-0000-000000000001", PermissionStatus: "approved", ArtifactInput: ArtifactInput{Kind: "firmware", Bytes: 4, URL: "https://drive.google.com/file/d/file_123456789/view", SHA256: strings.Repeat("a", 64), Format: "bin"}}}
	d := &fakeDrive{size: 4, checksum: s.artifact.SHA256}
	h, err := newHandler(nil, s, Config{AdminToken: testToken, AdminSubject: "admin", OperatorToken: operator}, DownloadOptions{d, "https://api.example.org", strings.Repeat("s", 64)})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		method, path, token string
		status              int
	}{
		{"GET", "/v1/catalog/artifacts/" + s.artifact.ID, operator, 200},
		{"POST", "/v1/operator/artifacts/" + s.artifact.ID + "/download-ticket", operator, 200},
		{"POST", "/v1/operator/artifacts/" + s.artifact.ID + "/download-ticket", testToken, 200},
		{"POST", "/v1/operator/artifacts/" + s.artifact.ID + "/download-ticket", "", 401},
		{"POST", "/v1/admin/artifacts", operator, 403},
		{"POST", "/v1/admin/emulators/refresh", operator, 403},
		{"GET", "/v1/admin/drive/files/file_123456789", operator, 403},
		{"POST", "/v1/admin/artifacts/" + s.artifact.ID + "/download-ticket", operator, 403},
		{"DELETE", "/v1/catalog/artifacts/" + s.artifact.ID, operator, 403},
		{"POST", "/v1/operator/unknown", operator, 403},
	} {
		t.Run(tc.method+tc.path+fmt.Sprint(tc.status), func(t *testing.T) {
			before := s.calls
			r := httptest.NewRequest(tc.method, tc.path, nil)
			r.Header.Set("Authorization", "Bearer "+tc.token)
			r.Header.Set("X-Role", "Sengoku-Admin")
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != tc.status {
				t.Fatalf("status %d, want %d", w.Code, tc.status)
			}
			if tc.status >= 400 && s.calls != before {
				t.Fatal("denied request reached artifact store")
			}
		})
	}
	for _, token := range []string{"short", testToken, strings.Repeat("a", 32) + "\n"} {
		if (Config{AdminToken: testToken, AdminSubject: "admin", OperatorToken: token}).Validate() == nil {
			t.Fatal("accepted unsafe operator token")
		}
	}
	h, err = newHandler(nil, s, Config{AdminToken: testToken, AdminSubject: "admin"})
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("GET", "/v1/catalog/artifacts/"+s.artifact.ID, nil)
	r.Header.Set("Authorization", "Bearer "+operator)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 401 {
		t.Fatal("operator role enabled without a configured key")
	}
}

type fakeStore struct {
	calls   int
	subject string
	err     error
	input   ArtifactInput
}

func (s *fakeStore) CreateArtifact(_ context.Context, a ArtifactInput, subject string) (Artifact, error) {
	s.calls++
	s.subject = subject
	s.input = a
	return Artifact{ID: "00000000-0000-0000-0000-000000000001", ArtifactInput: a}, s.err
}
func (s *fakeStore) GetArtifact(context.Context, string) (Artifact, error) { return Artifact{}, s.err }
func validInput() ArtifactInput {
	return ArtifactInput{Kind: "save_data", Bytes: 128, URL: "https://downloads.example.org/save.bin", SHA256: strings.Repeat("a", 64), Format: "bin"}
}
func TestArtifactAuthenticationAndValidation(t *testing.T) {
	good, _ := json.Marshal(validInput())
	for _, tc := range []struct {
		name, token, body string
		status            int
	}{
		{"missing credential", "", string(good), 401},
		{"claimed role is not a credential", "Venue-Operator", string(good), 401},
		{"invalid credential", strings.Repeat("x", 40), string(good), 401},
		{"unknown role field", testToken, strings.TrimSuffix(string(good), "}") + `,"role":"Sengoku-Admin"}`, 400},
		{"trailing object", testToken, string(good) + `{}`, 400},
		{"oversized", testToken, `{"url":"` + strings.Repeat("x", 70*1024) + `"}`, 413},
		{"missing required fields", testToken, `{"kind":"game"}`, 400},
		{"valid", testToken, string(good), 201},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := &fakeStore{}
			h, err := newHandler(nil, store, Config{AdminToken: testToken, AdminSubject: "trusted-server-subject"})
			if err != nil {
				t.Fatal(err)
			}
			r := httptest.NewRequest("POST", "/v1/admin/artifacts", strings.NewReader(tc.body))
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("X-Role", "Sengoku-Admin")
			if tc.token != "" {
				r.Header.Set("Authorization", "Bearer "+tc.token)
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != tc.status {
				t.Fatalf("got %d: %s", w.Code, w.Body.String())
			}
			if tc.status != 201 && store.calls != 0 {
				t.Fatal("rejected request reached database")
			}
			if tc.status == 201 && (store.subject != "trusted-server-subject" || w.Header().Get("Location") == "") {
				t.Fatal("missing server subject or resource location")
			}
		})
	}
	if _, err := NewHandler(nil, Config{}); err == nil {
		t.Fatal("empty authentication accepted")
	}
	for _, tc := range []struct {
		err    error
		status int
	}{{ErrConflict, 409}, {ErrNotFound, 404}, {fmt.Errorf("password=secret database detail"), 500}} {
		store := &fakeStore{err: tc.err}
		h, _ := newHandler(nil, store, Config{AdminToken: testToken, AdminSubject: "admin"})
		r := httptest.NewRequest("POST", "/v1/admin/artifacts", strings.NewReader(string(good)))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Authorization", "Bearer "+testToken)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.status || strings.Contains(w.Body.String(), "secret") {
			t.Fatal(w.Code, w.Body.String())
		}
	}
}
func TestArtifactInput(t *testing.T) {
	for _, change := range []func(*ArtifactInput){
		func(a *ArtifactInput) { a.Kind = "other" }, func(a *ArtifactInput) { a.Bytes = -1 }, func(a *ArtifactInput) { a.Bytes = 0 },
		func(a *ArtifactInput) { a.InstalledBytes = -1 }, func(a *ArtifactInput) { a.URL = "http://example.org/a" },
		func(a *ArtifactInput) { a.URL = "https://user:password@example.org/a" }, func(a *ArtifactInput) { a.URL = "https://127.0.0.1/a" },
		func(a *ArtifactInput) { a.SHA256 = "bad" },
		func(a *ArtifactInput) { a.EditionID = "bad" }, func(a *ArtifactInput) { a.Filename = "../save.bin" },
	} {
		a := validInput()
		change(&a)
		if a.Validate() == nil {
			t.Fatalf("accepted invalid input: %+v", a)
		}
	}
}
func TestMinimalGameArtifactRequest(t *testing.T) {
	base := `{"name":"Synthetic game","releaseId":"00000000-0000-0000-0000-000000000002","bytes":4,"genreId":"racing","platform":"ps2","emulatorSlug":"pcsx2","format":"7z","driveFileId":"file_123456789"}`
	for _, tc := range []struct {
		name, body, filename string
		status               int
	}{
		{"minimal", base, "game.7z", 201},
		{"zip", strings.Replace(base, `"format":"7z"`, `"format":"zip"`, 1), "game.zip", 201},
		{"uppercase-zip", strings.Replace(base, `"format":"7z"`, `"format":".ZIP"`, 1), "game.ZIP", 201},
		{"zip-mismatch", strings.Replace(base, `"format":"7z"`, `"format":"zip"`, 1), "game.7z", 400},
		{"link", strings.Replace(base, `"driveFileId":"file_123456789"`, `"url":"https://drive.google.com/file/d/file_123456789/view"`, 1), "game.7z", 201},
		{"size", strings.Replace(base, `"bytes":4`, `"bytes":5`, 1), "game.7z", 409},
		{"format", strings.Replace(base, `"format":"7z"`, `"format":"iso"`, 1), "game.7z", 400},
		{"emulator", strings.Replace(base, `"pcsx2"`, `"dolphin"`, 1), "game.7z", 400},
		{"release", strings.Replace(base, `00000000-0000-0000-0000-000000000002`, `not-a-release`, 1), "game.7z", 400},
		{"missing-file", strings.Replace(base, `,"driveFileId":"file_123456789"`, ``, 1), "game.7z", 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &fakeStore{}
			d := &fakeDrive{size: 4, checksum: strings.Repeat("a", 64), name: tc.filename}
			h, err := newHandler(nil, s, Config{AdminToken: testToken, AdminSubject: "admin"}, DownloadOptions{d, "https://api.example.org", strings.Repeat("s", 64)})
			if err != nil {
				t.Fatal(err)
			}
			r := httptest.NewRequest(http.MethodPost, "/v1/admin/artifacts", strings.NewReader(tc.body))
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("Authorization", "Bearer "+testToken)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != tc.status {
				t.Fatal(w.Code, w.Body.String())
			}
			if tc.status == 201 {
				if s.calls != 1 || s.input.Kind != "game" || s.input.Filename != d.name || s.input.Format != fileFormat(d.name) || s.input.SHA256 != d.checksum || s.input.InstalledBytes != 0 {
					t.Fatal(s.input)
				}
				if strings.Contains(w.Body.String(), "permission") || strings.Contains(w.Body.String(), "license") {
					t.Fatal("redundant evidence fields", w.Body.String())
				}
			} else if s.calls != 0 {
				t.Fatal("invalid game reached database")
			}
		})
	}
}

func TestPostgresArtifacts(t *testing.T) {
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
	store := Store{db}
	input := validInput()
	input.SHA256 = strings.ReplaceAll(uuid.NewString(), "-", "") + strings.ReplaceAll(uuid.NewString(), "-", "")
	var before, after int
	if err = db.QueryRow(`SELECT count(*) FROM catalog.artifacts`).Scan(&before); err != nil {
		t.Fatal(err)
	}
	missing := input
	missing.EditionID = uuid.NewString()
	missing.Filename = "save.bin"
	if _, err = store.CreateArtifact(ctx, missing, "admin"); err != ErrNotFound {
		t.Fatal("missing edition", err)
	}
	if err = db.QueryRow(`SELECT count(*) FROM catalog.artifacts`).Scan(&after); err != nil || after != before {
		t.Fatal("failed link leaked artifact", err)
	}
	a, err := store.CreateArtifact(ctx, input, "admin")
	if err != nil {
		t.Fatal(err)
	}
	got, err := store.GetArtifact(ctx, a.ID)
	if err != nil || got.Kind != "save_data" || got.Bytes != 128 || got.URL != input.URL {
		t.Fatal(got, err)
	}
	if _, err = store.CreateArtifact(ctx, input, "admin"); err != ErrConflict {
		t.Fatal("duplicate", err)
	}
	if err = db.QueryRow(`SELECT count(*) FROM catalog.artifact_sources WHERE artifact_id=$1`, a.ID).Scan(&after); err != nil || after != 1 {
		t.Fatal("duplicate source", err)
	}
	h, _ := NewHandler(db, Config{AdminToken: testToken, AdminSubject: "admin"})
	// Persist all five provider releases without live upstream calls in CI,
	// then verify PostgreSQL is the exported authority and reads reuse the cache.
	var refreshCalls atomic.Int32
	emulators := &emulatorCatalog{db: db, client: releaseFixtureClient(t, releaseFixtures(), func(string) { refreshCalls.Add(1) })}
	for i := 0; i < 2; i++ {
		if _, err = emulators.get(ctx, false); err != nil {
			t.Fatal(err)
		}
	}
	if refreshCalls.Load() != 7 {
		t.Fatal("release refresh was not cached", refreshCalls.Load())
	}
	published, err := emucatalog.Export(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	expectedVersions := map[string]string{"duckstation": "rolling-20261205-010000-123", "pcsx2": "v2.9.0", "dolphin": "2612", "rpcs3": "0.0.44-20691", "eden": "v0.3.0"}
	for _, p := range published.Packages {
		if p.Version != expectedVersions[p.Slug] {
			t.Fatal("API did not persist provider release", p.Slug, p.Version)
		}
	}
	if _, err = emulators.get(ctx, true); err != nil {
		t.Fatal("forced refresh failed", err)
	}
	if refreshCalls.Load() != 12 {
		t.Fatal("forced refresh did not recheck five feeds or redownloaded unchanged archives", refreshCalls.Load())
	}
	for _, path := range []string{"/v1/catalog/genres", "/v1/catalog/suites", "/v1/catalog/games?genre=platform", "/v1/catalog/emulators/pcsx2/onboarding", "/v1/catalog/artifacts/" + a.ID} {
		r := httptest.NewRequest(http.MethodGet, path, nil)
		r.Header.Set("Authorization", "Bearer "+testToken)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 200 || !json.Valid(w.Body.Bytes()) {
			t.Fatal(path, w.Code, w.Body.String())
		}
	}
	// A new title needs no pre-created game, edition, evidence URL or release year.
	var suiteID, platformID string
	err = db.QueryRow(`SELECT id FROM catalog.suites WHERE genre_id='racing'`).Scan(&suiteID)
	if err != nil {
		t.Fatal(err)
	}
	platformID = uuid.NewString()
	if _, err = db.Exec(`INSERT INTO catalog.platforms(id,slug,name,category) VALUES($1,'ps2','PlayStation 2','console') ON CONFLICT(slug) DO NOTHING`, platformID); err != nil {
		t.Fatal(err)
	}
	releaseID := uuid.NewString()
	if _, err = db.Exec(`INSERT INTO catalog.suite_releases(id,suite_id,version,status,created_by_subject) SELECT $1,$2,COALESCE(max(version),0)+1,'draft','test' FROM catalog.suite_releases WHERE suite_id=$2`, releaseID, suiteID); err != nil {
		t.Fatal(err)
	}
	game := ArtifactInput{Name: "Synthetic API game " + uuid.NewString(), ReleaseID: releaseID, GenreID: "racing", Platform: "ps2", EmulatorSlug: "pcsx2", Kind: "game", Bytes: 100, URL: "https://drive.google.com/file/d/file_123456789/view", SHA256: strings.ReplaceAll(uuid.NewString()+uuid.NewString(), "-", ""), Filename: "game.7z", Format: "7z"}
	created, err := store.CreateArtifact(ctx, game, "admin")
	if err != nil {
		t.Fatal("minimal game transaction", err)
	}
	stored, err := store.GetArtifact(ctx, created.ID)
	if err != nil || stored.Name != game.Name || stored.EditionID != created.EditionID || stored.Filename != "game.7z" || stored.PermissionStatus != "approved" {
		t.Fatal("registered game metadata", stored, err)
	}
	var title, genre, source, adapter string
	var unknownYear bool
	if err = db.QueryRow(`SELECT g.title,gg.genre_id,s.source_url,e.emulator_slug,g.release_year IS NULL FROM catalog.game_editions e JOIN catalog.games g ON g.id=e.game_id JOIN catalog.game_genres gg ON gg.game_id=g.id JOIN catalog.suite_games sg ON sg.edition_id=e.id JOIN catalog.game_edition_artifacts l ON l.edition_id=e.id JOIN catalog.artifact_sources s ON s.artifact_id=l.artifact_id WHERE e.id=$1 AND sg.release_id=$2`, created.EditionID, releaseID).Scan(&title, &genre, &source, &adapter, &unknownYear); err != nil || title != game.Name || genre != "racing" || source != game.URL || adapter != "pcsx2" || !unknownYear {
		t.Fatal("game registration incomplete", err)
	}
	if _, err = store.CreateArtifact(ctx, game, "admin"); err != ErrConflict {
		t.Fatal("game duplicate", err)
	}
	if err = db.QueryRow(`SELECT count(*) FROM catalog.suite_games WHERE release_id=$1`, releaseID).Scan(&after); err != nil || after != 1 {
		t.Fatal("duplicate membership", after, err)
	}
	game.SHA256 = strings.ReplaceAll(uuid.NewString()+uuid.NewString(), "-", "")
	game.GenreID = "fighting"
	if _, err = store.CreateArtifact(ctx, game, "admin"); !errors.Is(err, ErrCatalogInput) {
		t.Fatal("genre mismatch", err)
	}
	game.GenreID = "racing"
	if _, err = db.Exec(`UPDATE catalog.suite_releases SET status='published',manifest_sha256=repeat('a',64),signature='test',published_at=now() WHERE id=$1`, releaseID); err != nil {
		t.Fatal(err)
	}
	if _, err = store.CreateArtifact(ctx, game, "admin"); !errors.Is(err, ErrCatalogConflict) {
		t.Fatal("published release changed", err)
	}
	if err = db.QueryRow(`SELECT count(*) FROM catalog.artifacts WHERE sha256=$1`, game.SHA256).Scan(&after); err != nil || after != 0 {
		t.Fatal("failed registration leaked artifact", err)
	}
}
