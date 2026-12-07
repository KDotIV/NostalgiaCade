package catalogapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"

	"github.com/KdotIV/NostalgiaCade/internal/drive"
	"github.com/KdotIV/NostalgiaCade/internal/emucatalog"
	"github.com/KdotIV/NostalgiaCade/internal/suiteplan"
	"github.com/google/uuid"
)

type suiteStore interface {
	InstallableSuites(context.Context) ([]suiteplan.Summary, error)
	SuitePlan(context.Context, string) (suiteplan.Envelope, error)
	PublishSuite(context.Context, string, string, string) (suiteplan.Envelope, error)
}

func mountSuites(mux *http.ServeMux, store suiteStore, config Config, downloads DownloadOptions) {
	mux.HandleFunc("GET /v1/catalog/installable-suites", func(w http.ResponseWriter, r *http.Request) {
		plans, err := store.InstallableSuites(r.Context())
		if err != nil {
			storeError(w, err)
			return
		}
		respond(w, http.StatusOK, plans)
	})
	mux.HandleFunc("GET /v1/catalog/suite-releases/{id}/plan", func(w http.ResponseWriter, r *http.Request) {
		id, err := uuid.Parse(r.PathValue("id"))
		if err != nil {
			problem(w, 400, "invalid suite release id")
			return
		}
		plan, err := store.SuitePlan(r.Context(), id.String())
		if err != nil {
			storeError(w, err)
			return
		}
		w.Header().Set("ETag", `"`+plan.SHA256+`"`)
		respond(w, http.StatusOK, plan)
	})
	mux.HandleFunc("POST /v1/admin/suite-releases/{id}/publish", func(w http.ResponseWriter, r *http.Request) {
		id, err := uuid.Parse(r.PathValue("id"))
		if err != nil {
			problem(w, 400, "invalid suite release id")
			return
		}
		if len(downloads.SigningKey) < 32 {
			problem(w, 503, "suite publication requires the configured catalog signing key")
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 1024)
		defer r.Body.Close()
		decoder := json.NewDecoder(r.Body)
		decoder.DisallowUnknownFields()
		var input struct{}
		if err := decoder.Decode(&input); err != nil && err != io.EOF {
			badJSON(w, err)
			return
		}
		if err := decoder.Decode(&input); err != io.EOF {
			badJSON(w, err)
			return
		}
		plan, err := store.PublishSuite(r.Context(), id.String(), downloads.SigningKey, config.AdminSubject)
		if err != nil {
			storeError(w, err)
			return
		}
		w.Header().Set("Location", "/v1/catalog/suite-releases/"+id.String()+"/plan")
		respond(w, http.StatusOK, plan)
	})
}

func (s Store) InstallableSuites(ctx context.Context) ([]suiteplan.Summary, error) {
	// List only the selected published release. Exact-ID plan reads additionally
	// permit an older published release so an in-progress install can resume.
	rows, err := s.DB.QueryContext(ctx, `SELECT r.id FROM catalog.suites s JOIN catalog.suite_releases r ON r.id=s.selected_release_id WHERE r.status='published' ORDER BY s.genre_id,s.name,r.id LIMIT 101`)
	if err != nil {
		return nil, err
	}
	ids := []string{}
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	if len(ids) > 100 {
		return nil, fmt.Errorf("%w: too many selected suite releases", ErrCatalogConflict)
	}
	result := []suiteplan.Summary{}
	for _, id := range ids {
		p, err := s.SuitePlan(ctx, id)
		// A revoked artifact or withdrawn/invalid release must not remain
		// advertised as installable. Database failures still fail the request.
		if errors.Is(err, ErrCatalogConflict) || errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		result = append(result, p.Plan.Summary())
	}
	return result, nil
}

func (s Store) SuitePlan(ctx context.Context, id string) (suiteplan.Envelope, error) {
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return suiteplan.Envelope{}, err
	}
	defer tx.Rollback()
	plan, err := loadPublishedPlan(ctx, tx, id)
	if err != nil {
		return suiteplan.Envelope{}, err
	}
	if err = validateCurrentArtifacts(ctx, tx, plan.Plan); err != nil {
		return suiteplan.Envelope{}, err
	}
	if err = tx.Commit(); err != nil {
		return suiteplan.Envelope{}, err
	}
	return plan, nil
}

func loadPublishedPlan(ctx context.Context, tx *sql.Tx, id string) (suiteplan.Envelope, error) {
	var raw []byte
	var state, hash, signature, suiteID, genre string
	var version int
	err := tx.QueryRowContext(ctx, `SELECT r.status,r.manifest,COALESCE(r.manifest_sha256,''),COALESCE(r.signature,''),r.suite_id,s.genre_id,r.version FROM catalog.suite_releases r JOIN catalog.suites s ON s.id=r.suite_id WHERE r.id=$1`, id).Scan(&state, &raw, &hash, &signature, &suiteID, &genre, &version)
	if errors.Is(err, sql.ErrNoRows) {
		return suiteplan.Envelope{}, ErrNotFound
	}
	if err != nil {
		return suiteplan.Envelope{}, err
	}
	if state != "published" {
		return suiteplan.Envelope{}, fmt.Errorf("%w: suite release is not published or has been withdrawn", ErrCatalogConflict)
	}
	if len(raw) > 4*1024*1024 {
		return suiteplan.Envelope{}, fmt.Errorf("%w: published suite exceeds the supported size", ErrCatalogConflict)
	}
	var envelope suiteplan.Envelope
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&envelope) != nil || envelope.Validate() != nil || envelope.SHA256 != hash || envelope.Signature != signature || envelope.Plan.ReleaseID != id || envelope.Plan.SuiteID != suiteID || envelope.Plan.GenreID != genre || envelope.Plan.ReleaseVersion != version {
		return suiteplan.Envelope{}, fmt.Errorf("%w: published suite integrity validation failed", ErrCatalogConflict)
	}
	return envelope, nil
}

func validateCurrentArtifacts(ctx context.Context, tx *sql.Tx, p suiteplan.Plan) error {
	for _, game := range p.Games {
		source := game.Source
		if source.Kind == "import" {
			continue
		}
		var hash, permission, format string
		var bytes, installed int64
		err := tx.QueryRowContext(ctx, `SELECT a.sha256,a.download_bytes,a.installed_bytes,a.permission_status,a.format FROM catalog.artifacts a JOIN catalog.game_edition_artifacts l ON l.artifact_id=a.id WHERE a.id=$1 AND l.edition_id=$2 AND a.kind='game' AND NOT l.reference_only AND l.filename=$3`, source.ArtifactID, game.EditionID, source.Filename).Scan(&hash, &bytes, &installed, &permission, &format)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("%w: a published game artifact is no longer available", ErrCatalogConflict)
		}
		if err != nil {
			return err
		}
		if permission != "approved" || hash != source.SHA256 || bytes != source.Bytes || installed != source.InstalledBytes || canonicalFormat(format) != source.Format {
			return fmt.Errorf("%w: a published game artifact changed or was revoked", ErrCatalogConflict)
		}
		var urls []string
		rows, err := tx.QueryContext(ctx, `SELECT source_url FROM catalog.artifact_sources WHERE artifact_id=$1 AND mode='authorized_url' ORDER BY id`, source.ArtifactID)
		if err != nil {
			return err
		}
		for rows.Next() {
			var u string
			if err = rows.Scan(&u); err != nil {
				rows.Close()
				return err
			}
			urls = append(urls, u)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return err
		}
		// Ticket lookup uses the same first authorized source as GetArtifact.
		fileID := ""
		if len(urls) > 0 {
			fileID, _ = drive.FileID(urls[0])
		}
		if len(urls) == 0 || (source.Kind == "ticket" && fileID != source.ProviderFileID) || (source.Kind == "https" && urls[0] != source.URL) {
			return fmt.Errorf("%w: a published game source changed", ErrCatalogConflict)
		}
	}
	return nil
}

func (s Store) PublishSuite(ctx context.Context, id, signingKey, subject string) (suiteplan.Envelope, error) {
	if strings.TrimSpace(subject) == "" || len(signingKey) < 32 {
		return suiteplan.Envelope{}, fmt.Errorf("%w: configured publisher and signing key are required", ErrCatalogInput)
	}
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return suiteplan.Envelope{}, err
	}
	defer tx.Rollback()
	p := suiteplan.Plan{Version: suiteplan.Version, ReleaseID: id, Games: []suiteplan.Game{}, Emulators: []emucatalog.Package{}, Prerequisites: []suiteplan.Prerequisite{}}
	var status string
	err = tx.QueryRowContext(ctx, `SELECT r.status,r.suite_id,r.version,s.name,s.genre_id FROM catalog.suite_releases r JOIN catalog.suites s ON s.id=r.suite_id WHERE r.id=$1 FOR UPDATE OF r`, id).Scan(&status, &p.SuiteID, &p.ReleaseVersion, &p.Name, &p.GenreID)
	if errors.Is(err, sql.ErrNoRows) {
		return suiteplan.Envelope{}, ErrNotFound
	}
	if err != nil {
		return suiteplan.Envelope{}, err
	}
	if status == "published" {
		existing, err := loadPublishedPlan(ctx, tx, id)
		if err != nil {
			return suiteplan.Envelope{}, err
		}
		if err = validateCurrentArtifacts(ctx, tx, existing.Plan); err != nil {
			return suiteplan.Envelope{}, err
		}
		return existing, tx.Commit()
	}
	if status != "draft" {
		return suiteplan.Envelope{}, fmt.Errorf("%w: only draft releases can be published", ErrCatalogConflict)
	}
	rows, err := tx.QueryContext(ctx, `SELECT COALESCE(e.game_key,''),e.id,g.title,COALESCE(e.emulator_slug,''),sg.emulator_release_id,p.slug,e.region,COALESCE(g.release_year,0),g.players_min,g.players_max,COALESCE(e.metadata->'presentation','{}'),COALESCE(er.manifest,'null'),COALESCE(em.slug,''),COALESCE(er.os,''),COALESCE(er.architecture,''),EXISTS(SELECT 1 FROM catalog.game_genres gg WHERE gg.game_id=g.id AND gg.genre_id=$2) FROM catalog.suite_games sg JOIN catalog.game_editions e ON e.id=sg.edition_id JOIN catalog.games g ON g.id=e.game_id JOIN catalog.platforms p ON p.id=e.platform_id LEFT JOIN catalog.emulator_releases er ON er.id=sg.emulator_release_id LEFT JOIN catalog.emulators em ON em.id=er.emulator_id WHERE sg.release_id=$1 ORDER BY sg.display_order,e.id LIMIT 101`, id, p.GenreID)
	if err != nil {
		return suiteplan.Envelope{}, err
	}
	packages := map[string]emucatalog.Package{}
	for rows.Next() {
		var game suiteplan.Game
		var metadata, pkgRaw []byte
		var emulatorSlug, os, arch string
		var matchesGenre bool
		var emulatorRelease sql.NullString
		if err = rows.Scan(&game.ID, &game.EditionID, &game.Title, &game.EmulatorID, &emulatorRelease, &game.Metadata.Platform, &game.Metadata.Region, &game.Metadata.ReleaseYear, &game.Metadata.PlayersMin, &game.Metadata.PlayersMax, &metadata, &pkgRaw, &emulatorSlug, &os, &arch, &matchesGenre); err != nil {
			rows.Close()
			return suiteplan.Envelope{}, err
		}
		if !matchesGenre {
			rows.Close()
			return suiteplan.Envelope{}, fmt.Errorf("%w: game is not associated with the release genre", ErrCatalogConflict)
		}
		game.EmulatorReleaseID = emulatorRelease.String
		game.Metadata.EditionID = game.EditionID
		platform, region := game.Metadata.Platform, game.Metadata.Region
		if err = json.Unmarshal(metadata, &game.Metadata); err != nil {
			rows.Close()
			return suiteplan.Envelope{}, fmt.Errorf("%w: invalid game display metadata", ErrCatalogConflict)
		}
		// Canonical identity cannot be overridden by a presentation object.
		game.Metadata.EditionID = game.EditionID
		game.Metadata.Platform, game.Metadata.Region = platform, region
		var pkg emucatalog.Package
		if !emulatorRelease.Valid || json.Unmarshal(pkgRaw, &pkg) != nil || pkg.Validate() != nil || emulatorSlug != game.EmulatorID || pkg.Slug != game.EmulatorID || os != "windows" || arch != "x64" {
			rows.Close()
			return suiteplan.Envelope{}, fmt.Errorf("%w: game has no valid pinned Windows emulator release", ErrCatalogConflict)
		}
		if existing, ok := packages[pkg.Slug]; ok && (existing.Version != pkg.Version || existing.SHA256 != pkg.SHA256) {
			rows.Close()
			return suiteplan.Envelope{}, fmt.Errorf("%w: conflicting emulator pins", ErrCatalogConflict)
		}
		packages[pkg.Slug] = pkg
		p.Games = append(p.Games, game)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return suiteplan.Envelope{}, err
	}
	for i := range p.Games {
		source, err := publicationSource(ctx, tx, p.Games[i])
		if err != nil {
			return suiteplan.Envelope{}, err
		}
		p.Games[i].Source = source
	}
	for _, pkg := range packages {
		p.Emulators = append(p.Emulators, pkg)
	}
	sort.Slice(p.Emulators, func(i, j int) bool { return p.Emulators[i].Slug < p.Emulators[j].Slug })
	steps, err := tx.QueryContext(ctx, `SELECT emulator_slug,step_key,instructions FROM catalog.onboarding_steps ORDER BY emulator_slug,step_key`)
	if err != nil {
		return suiteplan.Envelope{}, err
	}
	for steps.Next() {
		var emulator, key string
		var raw []byte
		var step suiteplan.Prerequisite
		if err = steps.Scan(&emulator, &key, &raw); err != nil {
			steps.Close()
			return suiteplan.Envelope{}, err
		}
		if _, ok := packages[emulator]; !ok {
			continue
		}
		if json.Unmarshal(raw, &step) != nil || step.Emulator != emulator || step.Kind != key {
			steps.Close()
			return suiteplan.Envelope{}, fmt.Errorf("%w: invalid emulator prerequisite", ErrCatalogConflict)
		}
		p.Prerequisites = append(p.Prerequisites, step)
	}
	err = steps.Err()
	steps.Close()
	if err != nil {
		return suiteplan.Envelope{}, err
	}
	envelope, err := suiteplan.Sign(p, signingKey)
	if err != nil {
		return suiteplan.Envelope{}, fmt.Errorf("%w: %s", ErrCatalogConflict, err)
	}
	body, err := json.Marshal(envelope)
	if err != nil {
		return suiteplan.Envelope{}, err
	}
	_, err = tx.ExecContext(ctx, `UPDATE catalog.suite_releases SET manifest=$2,manifest_sha256=$3,signature=$4,status='published',published_at=now() WHERE id=$1 AND status='draft'`, id, string(body), envelope.SHA256, envelope.Signature)
	if err != nil {
		return suiteplan.Envelope{}, err
	}
	if err = tx.Commit(); err != nil {
		return suiteplan.Envelope{}, err
	}
	return envelope, nil
}

func publicationSource(ctx context.Context, tx *sql.Tx, game suiteplan.Game) (suiteplan.Source, error) {
	rows, err := tx.QueryContext(ctx, `SELECT a.id,a.sha256,a.download_bytes,a.installed_bytes,a.format,a.permission_status,COALESCE(l.filename,''),l.reference_only,s.mode,COALESCE(s.source_url,'') FROM catalog.game_edition_artifacts l JOIN catalog.artifacts a ON a.id=l.artifact_id JOIN catalog.artifact_sources s ON s.artifact_id=a.id WHERE l.edition_id=$1 AND a.kind='game' ORDER BY a.id,s.id`, game.EditionID)
	if err != nil {
		return suiteplan.Source{}, err
	}
	defer rows.Close()
	downloads, imports := []suiteplan.Source{}, []suiteplan.Source{}
	seenDownloads, seenImports := map[string]bool{}, map[string]bool{}
	for rows.Next() {
		var source suiteplan.Source
		var permission, mode, url string
		if err = rows.Scan(&source.ArtifactID, &source.SHA256, &source.Bytes, &source.InstalledBytes, &source.Format, &permission, &source.Filename, &source.Reference, &mode, &url); err != nil {
			return suiteplan.Source{}, err
		}
		source.Format = canonicalFormat(source.Format)
		if mode == "authorized_url" && permission == "approved" && !source.Reference {
			if game.EmulatorID == "rpcs3" {
				// An uploaded EBOOT is a useful local-import fingerprint, not a
				// complete downloadable PS3 game. Archives remain unknown imports.
				if !gameArchive(source.Format) && emucatalog.SupportsGameImage("rpcs3", source.Filename) && !seenImports[source.ArtifactID] {
					source.Kind = "import"
					source.Reference = true
					seenImports[source.ArtifactID] = true
					imports = append(imports, source)
				}
				continue
			}
			if seenDownloads[source.ArtifactID] {
				continue
			}
			seenDownloads[source.ArtifactID] = true
			if drive.IsURL(url) {
				if source.ProviderFileID, err = drive.FileID(url); err != nil {
					return suiteplan.Source{}, fmt.Errorf("%w: invalid Drive artifact source", ErrCatalogConflict)
				}
				source.Kind = "ticket"
			} else {
				source.Kind = "https"
				source.URL = url
			}
			downloads = append(downloads, source)
		} else if mode == "user_import" && !seenImports[source.ArtifactID] {
			if game.EmulatorID == "rpcs3" {
				if gameArchive(source.Format) || !emucatalog.SupportsGameImage("rpcs3", source.Filename) {
					continue
				}
				source.Reference = true
			}
			seenImports[source.ArtifactID] = true
			source.Kind = "import"
			imports = append(imports, source)
		}
	}
	if err = rows.Err(); err != nil {
		return suiteplan.Source{}, err
	}
	if len(downloads) > 1 {
		return suiteplan.Source{}, fmt.Errorf("%w: edition has multiple approved artifacts; select one before publication", ErrCatalogConflict)
	}
	if len(downloads) == 1 {
		return downloads[0], nil
	}
	if len(imports) > 1 {
		return suiteplan.Source{}, fmt.Errorf("%w: edition has multiple local fingerprints; select one before publication", ErrCatalogConflict)
	}
	if len(imports) == 1 {
		return imports[0], nil
	}
	return suiteplan.Source{Kind: "import", Reference: game.EmulatorID == "rpcs3"}, nil
}
