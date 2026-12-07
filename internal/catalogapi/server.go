// Package catalogapi provides the trusted Sengoku-Admin catalog service.
package catalogapi

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/KdotIV/NostalgiaCade/internal/drive"
	"github.com/google/uuid"
)

type artifactStore interface {
	CreateArtifact(context.Context, ArtifactInput, string) (Artifact, error)
	GetArtifact(context.Context, string) (Artifact, error)
}
type Config struct {
	AdminToken, AdminSubject, OperatorToken string
	// ReadOnlySnapshot is an opt-in local metadata test mode. In particular,
	// emulator discovery must not refresh remote URLs from a restored snapshot.
	ReadOnlySnapshot bool
}

func (c Config) Validate() error {
	if len(c.AdminToken) < 32 || strings.TrimSpace(c.AdminToken) != c.AdminToken || strings.ContainsAny(c.AdminToken, " \t\r\n") || strings.TrimSpace(c.AdminSubject) == "" {
		return fmt.Errorf("NCADE_ADMIN_TOKEN (at least 32 characters) and NCADE_ADMIN_SUBJECT are required")
	}
	if c.OperatorToken != "" && (len(c.OperatorToken) < 32 || strings.ContainsAny(c.OperatorToken, " \t\r\n") || c.OperatorToken == c.AdminToken) {
		return fmt.Errorf("NCADE_OPERATOR_TOKEN must be a separate secret of at least 32 characters without whitespace")
	}
	return nil
}

// NewHandler maps a server-configured bearer credential to Sengoku-Admin.
// No body, query, role header, or client-supplied subject can grant this role.
func NewHandler(db *sql.DB, config Config, options ...DownloadOptions) (http.Handler, error) {
	return newHandler(db, Store{DB: db}, config, options...)
}
func newHandler(db *sql.DB, store artifactStore, config Config, options ...DownloadOptions) (http.Handler, error) {
	if err := config.Validate(); err != nil {
		return nil, err
	}
	var downloads DownloadOptions
	if len(options) > 0 {
		downloads = options[0]
	}
	if err := downloads.Validate(); err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	content := mountDownloads(mux, store, downloads)
	plans := suiteStore(Store{DB: db})
	if custom, ok := store.(suiteStore); ok {
		plans = custom
	}
	mountSuites(mux, plans, config, downloads)
	mux.HandleFunc("POST /v1/admin/artifacts", func(w http.ResponseWriter, r *http.Request) {
		media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || media != "application/json" {
			problem(w, 415, "Content-Type must be application/json")
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 64*1024)
		defer r.Body.Close()
		decoder := json.NewDecoder(r.Body)
		decoder.DisallowUnknownFields()
		var input ArtifactInput
		if err = decoder.Decode(&input); err != nil {
			badJSON(w, err)
			return
		}
		var extra any
		if err = decoder.Decode(&extra); err != io.EOF {
			badJSON(w, err)
			return
		}
		if input.gameRequest() {
			if err = input.validateGame(); err != nil {
				problem(w, 400, err.Error())
				return
			}
			fileID := input.DriveFileID
			if input.URL != "" {
				linkID, parseErr := drive.FileID(input.URL)
				if parseErr != nil || (fileID != "" && fileID != linkID) {
					problem(w, 400, "supply a Drive file ID or a matching Drive file link")
					return
				}
				fileID = linkID
			}
			if !drive.ValidID(fileID) {
				problem(w, 400, "driveFileId or a Drive file link in url is required")
				return
			}
			if downloads.Drive == nil {
				problem(w, 503, "Drive downloads are not configured")
				return
			}
			file, inspectErr := downloads.Drive.Inspect(r.Context(), fileID)
			if inspectErr != nil {
				problem(w, 502, "Drive file unavailable in the configured folder")
				return
			}
			if input.Bytes != file.Size {
				problem(w, 409, "bytes differs from the uploaded Drive file size")
				return
			}
			if !digest.MatchString(file.SHA256) {
				problem(w, 409, "Drive has not supplied the file checksum yet; retry when upload processing is complete")
				return
			}
			if fileFormat(file.Name) != canonicalFormat(input.Format) {
				problem(w, 400, "format differs from the uploaded file's extension")
				return
			}
			input.Format = canonicalFormat(input.Format)
			input.DriveFileID, input.Filename, input.SHA256 = fileID, file.Name, file.SHA256
			input.URL = "https://drive.google.com/file/d/" + fileID + "/view"
			input.InstalledBytes = file.Size
			if gameArchive(input.Format) {
				input.InstalledBytes = 0
			} // Measured by the cabinet during extraction.
		}
		if err = input.Validate(); err != nil {
			problem(w, 400, err.Error())
			return
		}
		if !input.gameRequest() && drive.IsURL(input.URL) {
			fileID, err := drive.FileID(input.URL)
			if err != nil {
				problem(w, 400, err.Error())
				return
			}
			if downloads.Drive == nil {
				problem(w, 503, "Drive downloads are not configured")
				return
			}
			file, err := downloads.Drive.Inspect(r.Context(), fileID)
			if err != nil {
				problem(w, 502, "Drive file unavailable in the configured folder")
				return
			}
			if !matchesDrive(input, file) {
				problem(w, 409, "Drive content differs from catalog metadata")
				return
			}
			input.URL = "https://drive.google.com/file/d/" + fileID + "/view"
		}
		artifact, err := store.CreateArtifact(r.Context(), input, config.AdminSubject)
		if err != nil {
			storeError(w, err)
			return
		}
		w.Header().Set("Location", "/v1/catalog/artifacts/"+artifact.ID)
		respond(w, 201, artifact)
	})
	mux.HandleFunc("GET /v1/catalog/artifacts/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, err := uuid.Parse(r.PathValue("id"))
		if err != nil {
			problem(w, 400, "invalid artifact id")
			return
		}
		a, err := store.GetArtifact(r.Context(), id.String())
		if err != nil {
			storeError(w, err)
			return
		}
		respond(w, 200, a)
	})
	emulators := &emulatorCatalog{db: db, client: &http.Client{Timeout: 90 * time.Second}}
	emulatorHandler := func(w http.ResponseWriter, r *http.Request) {
		c, err := emulators.get(r.Context(), r.Method == http.MethodPost)
		if err != nil {
			problem(w, 503, "emulator release metadata could not be refreshed; retry shortly")
			return
		}
		respond(w, 200, c)
	}
	mux.HandleFunc("GET /v1/catalog/emulators", emulatorHandler)
	mux.HandleFunc("POST /v1/admin/emulators/refresh", emulatorHandler)
	mux.HandleFunc("GET /v1/catalog/genres", jsonQuery(db, `SELECT COALESCE(jsonb_agg(v),'[]') FROM (SELECT id,name,display_order AS "displayOrder",target_entries AS "targetEntries" FROM catalog.genres ORDER BY display_order) v`))
	mux.HandleFunc("GET /v1/catalog/suites", jsonQuery(db, `SELECT COALESCE(jsonb_agg(v),'[]') FROM (SELECT s.name,s.genre_id AS "genreId",r.id AS "releaseId",r.version,r.status,(s.selected_release_id=r.id) AS selected FROM catalog.suites s JOIN catalog.suite_releases r ON r.suite_id=s.id ORDER BY s.genre_id,r.version DESC) v`))
	mux.HandleFunc("GET /v1/catalog/games", func(w http.ResponseWriter, r *http.Request) {
		// Bound output and expose the IDs needed to attach an uploaded artifact.
		rawQuery(w, r, db, `SELECT COALESCE(jsonb_agg(v),'[]') FROM (SELECT g.id,g.title,e.id AS "editionId",e.game_key AS "gameKey",e.emulator_slug AS "emulatorSlug",p.slug AS platform,g.release_year AS "releaseYear",g.players_min AS "playersMin",g.players_max AS "playersMax",e.region,e.platform_title_id AS "platformTitleId",COALESCE(e.metadata->'presentation','{}') AS metadata,ARRAY(SELECT artifact_id FROM catalog.game_edition_artifacts WHERE edition_id=e.id ORDER BY artifact_id) AS "artifactIds",ARRAY(SELECT genre_id FROM catalog.game_genres WHERE game_id=g.id ORDER BY genre_id) AS genres,ARRAY(SELECT release_id FROM catalog.suite_games WHERE edition_id=e.id ORDER BY release_id) AS "releaseIds" FROM catalog.games g JOIN catalog.game_editions e ON e.game_id=g.id JOIN catalog.platforms p ON p.id=e.platform_id WHERE ($1='' OR EXISTS(SELECT 1 FROM catalog.game_genres gg WHERE gg.game_id=g.id AND gg.genre_id=$1)) ORDER BY g.title,e.id LIMIT 1000) v`, r.URL.Query().Get("genre"))
	})
	mux.HandleFunc("GET /v1/catalog/emulators/{slug}/onboarding", func(w http.ResponseWriter, r *http.Request) {
		rawQuery(w, r, db, `SELECT COALESCE(jsonb_agg(v),'[]') FROM (SELECT step_key AS "stepKey",instructions FROM catalog.onboarding_steps WHERE emulator_slug=$1 ORDER BY step_key) v`, r.PathValue("slug"))
	})
	expected := sha256.Sum256([]byte(config.AdminToken))
	operator := sha256.Sum256([]byte(config.OperatorToken))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if strings.HasPrefix(r.URL.Path, "/v1/downloads/") {
			if config.ReadOnlySnapshot {
				problem(w, 403, "artifact delivery is disabled for local snapshots")
				return
			}
			content.ServeHTTP(w, r)
			return
		}
		token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		actual := sha256.Sum256([]byte(token))
		isAdmin := subtle.ConstantTimeCompare(expected[:], actual[:]) == 1
		isOperator := subtle.ConstantTimeCompare(operator[:], actual[:]) == 1 && config.OperatorToken != ""
		if !ok || (!isAdmin && !isOperator) {
			w.Header().Set("WWW-Authenticate", `Bearer realm="NCade"`)
			problem(w, 401, "NCade API authentication required")
			return
		}
		// Authorize registered routes, not arbitrary URL prefixes or role headers.
		_, pattern := mux.Handler(r)
		operatorRead := r.Method == http.MethodGet && strings.HasPrefix(pattern, "GET /v1/catalog/")
		if config.ReadOnlySnapshot && (!operatorRead || pattern == "GET /v1/catalog/emulators" || pattern == "GET /v1/catalog/installable-suites" || pattern == "GET /v1/catalog/suite-releases/{id}/plan") {
			problem(w, 403, "local snapshot mode permits catalog metadata reads only; installation and remote release refresh are disabled")
			return
		}
		operatorTicket := pattern == "POST /v1/operator/artifacts/{id}/download-ticket"
		if !isAdmin && !operatorRead && !operatorTicket {
			problem(w, 403, "Sengoku-Admin access required for this operation")
			return
		}
		timeout := 15 * time.Second
		if r.URL.Path == "/v1/catalog/emulators" || r.URL.Path == "/v1/admin/emulators/refresh" {
			// New Dolphin/Eden releases require server-side streaming hashes.
			timeout = emulatorRefreshTimeout
			_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(timeout + 5*time.Second))
		}
		ctx, cancel := context.WithTimeout(r.Context(), timeout)
		defer cancel()
		mux.ServeHTTP(w, r.WithContext(ctx))
	}), nil
}
func respond(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
func problem(w http.ResponseWriter, status int, message string) {
	respond(w, status, map[string]string{"error": message})
}
func badJSON(w http.ResponseWriter, err error) {
	var limit *http.MaxBytesError
	if errors.As(err, &limit) {
		problem(w, 413, "request body is too large")
		return
	}
	problem(w, 400, "expected one valid JSON object with known fields")
}
func storeError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrCatalogInput):
		problem(w, 400, err.Error())
	case errors.Is(err, ErrCatalogConflict):
		problem(w, 409, err.Error())
	case errors.Is(err, ErrConflict):
		problem(w, 409, "artifact with this kind and SHA-256 already exists")
	case errors.Is(err, ErrNotFound):
		problem(w, 404, "artifact, suite release, platform or game edition not found")
	default:
		problem(w, 500, "catalog operation failed")
	}
}
func jsonQuery(db *sql.DB, query string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { rawQuery(w, r, db, query) }
}
func rawQuery(w http.ResponseWriter, r *http.Request, db *sql.DB, query string, args ...any) {
	var raw []byte
	if err := db.QueryRowContext(r.Context(), query, args...).Scan(&raw); err != nil {
		storeError(w, err)
		return
	}
	respond(w, 200, json.RawMessage(raw))
}
