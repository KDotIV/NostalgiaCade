package catalogapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"path"
	"regexp"
	"strings"
	"unicode"

	"github.com/KdotIV/NostalgiaCade/internal/emucatalog"
	"github.com/KdotIV/NostalgiaCade/internal/gamemetadata"
	"github.com/google/uuid"
)

var ErrConflict = errors.New("artifact already exists")
var ErrNotFound = errors.New("record not found")
var ErrCatalogInput = errors.New("invalid catalog input")
var ErrCatalogConflict = errors.New("catalog conflict")
var digest = regexp.MustCompile(`^[0-9a-f]{64}$`)
var formatName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)

type ArtifactInput struct {
	Name           string `json:"name,omitempty"`
	ReleaseID      string `json:"releaseId,omitempty"`
	GenreID        string `json:"genreId,omitempty"`
	Platform       string `json:"platform,omitempty"`
	EmulatorSlug   string `json:"emulatorSlug,omitempty"`
	DriveFileID    string `json:"driveFileId,omitempty"`
	Kind           string `json:"kind"`
	Bytes          int64  `json:"bytes"`
	InstalledBytes int64  `json:"installedBytes"`
	URL            string `json:"url"`
	SHA256         string `json:"sha256"`
	Format         string `json:"format"`
	EditionID      string `json:"editionId,omitempty"`
	Filename       string `json:"filename,omitempty"`
}
type Artifact struct {
	ID       string                `json:"id"`
	Metadata *gamemetadata.Details `json:"metadata,omitempty"`
	// Retained internally for compatibility with older catalog records.
	PermissionStatus string `json:"-"`
	ArtifactInput
}

func canonicalFormat(format string) string {
	format = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(format)), ".")
	if format == "tar.gz" || format == "tagz" {
		return "tgz"
	}
	return format
}
func fileFormat(filename string) string {
	if strings.HasSuffix(strings.ToLower(filename), ".tar.gz") {
		return "tgz"
	}
	return canonicalFormat(path.Ext(filename))
}
func gameArchive(format string) bool {
	return format == "zip" || format == "7z" || format == "rar" || format == "tgz"
}

func (a ArtifactInput) gameRequest() bool {
	return a.Name != "" || a.ReleaseID != "" || a.GenreID != "" || a.Platform != "" || a.EmulatorSlug != "" || a.DriveFileID != ""
}

func (a *ArtifactInput) validateGame() error {
	a.Name = strings.TrimSpace(a.Name)
	if a.Name == "" || len(a.Name) > 200 || strings.IndexFunc(a.Name, unicode.IsControl) >= 0 {
		return fmt.Errorf("name must be a game title of 1–200 characters")
	}
	if _, err := uuid.Parse(a.ReleaseID); err != nil {
		return fmt.Errorf("releaseId must identify an Arcade Suite release")
	}
	if !formatName.MatchString(a.GenreID) {
		return fmt.Errorf("genreId must be a catalog genre")
	}
	adapters := map[string]string{"ps1": "duckstation", "ps2": "pcsx2", "gamecube": "dolphin", "wii": "dolphin", "switch": "eden"}
	if adapters[a.Platform] == "" || adapters[a.Platform] != a.EmulatorSlug {
		return fmt.Errorf("platform and emulatorSlug must identify a supported downloadable game; PS3 folder games remain local references")
	}
	a.Format = canonicalFormat(a.Format)
	if !gameArchive(a.Format) && !emucatalog.SupportsGameImage(a.EmulatorSlug, "game."+a.Format) {
		return fmt.Errorf("format must be a supported game image, zip, 7z, rar or tar+gzip")
	}
	if a.Kind == "" {
		a.Kind = "game"
	}
	if a.Kind != "game" {
		return fmt.Errorf("suite registration requires kind game")
	}
	return nil
}

func validHTTPS(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && len(raw) <= 4096 && u.Scheme == "https" && u.Hostname() != "" && strings.Contains(u.Hostname(), ".") && net.ParseIP(u.Hostname()) == nil && u.Port() == "" && u.User == nil && u.Fragment == "" && !strings.ContainsAny(raw, "\r\n\x00")
}
func (a *ArtifactInput) Validate() error {
	if a.gameRequest() {
		if err := a.validateGame(); err != nil {
			return err
		}
	}
	switch a.Kind {
	case "game", "save_data", "firmware", "emulator", "utility", "artwork":
	default:
		return fmt.Errorf("kind must be game, save_data, firmware, emulator, utility or artwork")
	}
	if a.Bytes <= 0 || a.Bytes > 128*1024*1024*1024 || a.InstalledBytes < 0 || a.InstalledBytes > 128*1024*1024*1024 {
		return fmt.Errorf("bytes must be positive and installedBytes nonnegative, each at most 128 GiB")
	}
	if !validHTTPS(a.URL) {
		return fmt.Errorf("url must use HTTPS and a DNS host, without credentials, a custom port or fragment")
	}
	if !digest.MatchString(a.SHA256) || !formatName.MatchString(a.Format) {
		return fmt.Errorf("a lowercase SHA-256 and artifact format are required")
	}
	if a.EditionID != "" {
		if _, err := uuid.Parse(a.EditionID); err != nil {
			return fmt.Errorf("editionId must be a UUID")
		}
		if a.Filename == "" {
			return fmt.Errorf("filename is required when linking a game edition")
		}
	}
	if a.Filename != "" && (len(a.Filename) > 255 || strings.ContainsAny(a.Filename, "/\\:\r\n\x00<>\"|?*") || a.Filename == "." || a.Filename == ".." || strings.HasSuffix(a.Filename, ".") || strings.HasSuffix(a.Filename, " ")) {
		return fmt.Errorf("filename must be a plain filename")
	}
	return nil
}

type Store struct{ DB *sql.DB }

func (s Store) CreateArtifact(ctx context.Context, input ArtifactInput, subject string) (Artifact, error) {
	if err := input.Validate(); err != nil {
		return Artifact{}, err
	}
	if strings.TrimSpace(subject) == "" {
		return Artifact{}, fmt.Errorf("administrator subject is required")
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Artifact{}, err
	}
	defer tx.Rollback()
	if input.gameRequest() {
		if err = registerSuiteGame(ctx, tx, &input, subject); err != nil {
			return Artifact{}, err
		}
	}
	a := Artifact{ID: uuid.NewString(), ArtifactInput: input, PermissionStatus: "approved"}
	// Never silently change the contents, size, or download permission of an
	// existing digest. Duplicate requests return 409 and leave all rows intact.
	err = tx.QueryRowContext(ctx, `INSERT INTO catalog.artifacts(id,kind,sha256,download_bytes,installed_bytes,format,permission_status,created_by_subject) VALUES($1,$2,$3,$4,$5,$6,'approved',$7) ON CONFLICT(sha256,kind) DO NOTHING RETURNING id`, a.ID, a.Kind, a.SHA256, a.Bytes, a.InstalledBytes, a.Format, subject).Scan(&a.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return Artifact{}, ErrConflict
	}
	if err != nil {
		return Artifact{}, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO catalog.artifact_sources(id,artifact_id,mode,source_url) VALUES($1,$2,'authorized_url',$3)`, uuid.NewString(), a.ID, a.URL); err != nil {
		return Artifact{}, err
	}
	if a.EditionID != "" {
		// Lock the edition for the association; report a missing record before
		// the transaction can commit a dangling artifact or source.
		var id string
		if err = tx.QueryRowContext(ctx, `SELECT id FROM catalog.game_editions WHERE id=$1 FOR KEY SHARE`, a.EditionID).Scan(&id); errors.Is(err, sql.ErrNoRows) {
			return Artifact{}, ErrNotFound
		}
		if err != nil {
			return Artifact{}, err
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO catalog.game_edition_artifacts(edition_id,artifact_id,role,filename) VALUES($1,$2,$3,$4)`, a.EditionID, a.ID, a.Kind, a.Filename); err != nil {
			return Artifact{}, err
		}
	}
	return a, tx.Commit()
}

func (s Store) GetArtifact(ctx context.Context, id string) (Artifact, error) {
	var a Artifact
	err := s.DB.QueryRowContext(ctx, `SELECT a.id,a.kind,a.download_bytes,a.installed_bytes,s.source_url,a.sha256,a.format,a.permission_status,COALESCE(l.edition_id::text,''),COALESCE(l.filename,''),COALESCE(l.title,''),COALESCE(l.platform,''),COALESCE(l.emulator_slug,'') FROM catalog.artifacts a JOIN catalog.artifact_sources s ON s.artifact_id=a.id LEFT JOIN LATERAL (SELECT l.edition_id,l.filename,g.title,p.slug AS platform,e.emulator_slug FROM catalog.game_edition_artifacts l JOIN catalog.game_editions e ON e.id=l.edition_id JOIN catalog.games g ON g.id=e.game_id JOIN catalog.platforms p ON p.id=e.platform_id WHERE l.artifact_id=a.id ORDER BY l.edition_id LIMIT 1) l ON true WHERE a.id=$1 AND s.mode='authorized_url' ORDER BY s.id LIMIT 1`, id).Scan(&a.ID, &a.Kind, &a.Bytes, &a.InstalledBytes, &a.URL, &a.SHA256, &a.Format, &a.PermissionStatus, &a.EditionID, &a.Filename, &a.Name, &a.Platform, &a.EmulatorSlug)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	if err == nil && a.EditionID != "" {
		var raw []byte
		err = s.DB.QueryRowContext(ctx, `SELECT jsonb_build_object('editionId',e.id,'platform',p.slug,'region',e.region,'releaseYear',COALESCE(g.release_year,0),'playersMin',g.players_min,'playersMax',g.players_max) || COALESCE(e.metadata->'presentation','{}') FROM catalog.game_editions e JOIN catalog.games g ON g.id=e.game_id JOIN catalog.platforms p ON p.id=e.platform_id WHERE e.id=$1`, a.EditionID).Scan(&raw)
		if err == nil {
			a.Metadata = &gamemetadata.Details{}
			err = json.Unmarshal(raw, a.Metadata)
		}
	}
	return a, err
}

// The release lock serializes membership/order changes. The title lock prevents
// concurrent requests in different releases from creating duplicate game rows.
// All metadata and the artifact commit together, including duplicate failures.
func registerSuiteGame(ctx context.Context, tx *sql.Tx, a *ArtifactInput, subject string) error {
	var genre, state string
	err := tx.QueryRowContext(ctx, `SELECT s.genre_id,r.status FROM catalog.suite_releases r JOIN catalog.suites s ON s.id=r.suite_id WHERE r.id=$1 FOR UPDATE OF r`, a.ReleaseID).Scan(&genre, &state)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if genre != a.GenreID {
		return fmt.Errorf("%w: genreId differs from the suite release's genre", ErrCatalogInput)
	}
	if state != "draft" {
		return fmt.Errorf("%w: select a draft suite release; published releases are immutable", ErrCatalogConflict)
	}
	var platformID, emulatorRelease string
	if err = tx.QueryRowContext(ctx, `SELECT id FROM catalog.platforms WHERE slug=$1`, a.Platform).Scan(&platformID); errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	// Prefer the release already pinned for this emulator in this suite.
	err = tx.QueryRowContext(ctx, `SELECT r.id FROM catalog.emulator_releases r JOIN catalog.emulators e ON e.id=r.emulator_id WHERE e.slug=$1 AND r.os='windows' AND r.architecture='x64' AND r.manifest IS NOT NULL ORDER BY CASE WHEN EXISTS(SELECT 1 FROM catalog.suite_games sg WHERE sg.release_id=$2 AND sg.emulator_release_id=r.id) THEN 0 ELSE 1 END,r.verified_at DESC NULLS LAST,r.upstream_version DESC,r.id LIMIT 1`, a.EmulatorSlug, a.ReleaseID).Scan(&emulatorRelease)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("%w: emulator has no installable release", ErrCatalogInput)
	}
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended(lower($1),72643003))`, a.Name); err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, `SELECT g.id,g.title FROM catalog.games g WHERE lower(g.title)=lower($1) OR EXISTS(SELECT 1 FROM catalog.game_editions e WHERE e.game_id=g.id AND e.game_key=$1) ORDER BY g.id LIMIT 2`, a.Name)
	if err != nil {
		return err
	}
	var gameID, title string
	count := 0
	for rows.Next() {
		count++
		if err = rows.Scan(&gameID, &title); err != nil {
			rows.Close()
			return err
		}
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	if count > 1 {
		return fmt.Errorf("%w: game name matches multiple catalog games", ErrCatalogConflict)
	}
	if count == 0 {
		gameID = uuid.NewString()
		if _, err = tx.ExecContext(ctx, `INSERT INTO catalog.games(id,title,created_by_subject) VALUES($1,$2,$3)`, gameID, a.Name, subject); err != nil {
			return err
		}
	} else {
		a.Name = title
	}
	rows, err = tx.QueryContext(ctx, `SELECT id,COALESCE(emulator_slug,'') FROM catalog.game_editions WHERE game_id=$1 AND platform_id=$2 AND ($3='' OR id::text=$3) ORDER BY id LIMIT 2`, gameID, platformID, a.EditionID)
	if err != nil {
		return err
	}
	var editionID, adapter string
	count = 0
	for rows.Next() {
		count++
		if err = rows.Scan(&editionID, &adapter); err != nil {
			rows.Close()
			return err
		}
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	if count > 1 {
		return fmt.Errorf("%w: multiple game editions match; provide editionId", ErrCatalogConflict)
	}
	if count == 0 {
		if a.EditionID != "" {
			return fmt.Errorf("%w: editionId does not match the game and platform", ErrCatalogInput)
		}
		editionID = uuid.NewString()
		if _, err = tx.ExecContext(ctx, `INSERT INTO catalog.game_editions(id,game_id,platform_id,region,revision,game_key,emulator_slug) VALUES($1,$2,$3,'unspecified','unspecified',$4,$5)`, editionID, gameID, platformID, "game-"+editionID, a.EmulatorSlug); err != nil {
			return err
		}
	} else if adapter != a.EmulatorSlug {
		return fmt.Errorf("%w: existing game edition uses a different emulator", ErrCatalogConflict)
	}
	a.EditionID = editionID
	if _, err = tx.ExecContext(ctx, `INSERT INTO catalog.game_genres(game_id,genre_id) VALUES($1,$2) ON CONFLICT DO NOTHING`, gameID, a.GenreID); err != nil {
		return err
	}
	var membership bool
	var total, next int
	if err = tx.QueryRowContext(ctx, `SELECT count(*),COALESCE(max(display_order)+1,0),COALESCE(bool_or(edition_id=$2),false) FROM catalog.suite_games WHERE release_id=$1`, a.ReleaseID, editionID).Scan(&total, &next, &membership); err != nil {
		return err
	}
	if !membership && total >= 100 {
		return fmt.Errorf("%w: a suite release supports at most 100 games", ErrCatalogInput)
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO catalog.suite_games(release_id,edition_id,emulator_release_id,display_order) VALUES($1,$2,$3,$4) ON CONFLICT(release_id,edition_id) DO NOTHING`, a.ReleaseID, editionID, emulatorRelease, next)
	return err
}
