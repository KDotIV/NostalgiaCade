package catalogapi

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/KdotIV/NostalgiaCade/internal/drive"
	"github.com/google/uuid"
)

type DriveReader interface {
	Inspect(context.Context, string) (drive.File, error)
	Open(context.Context, string, string) (*http.Response, error)
}

type DownloadOptions struct {
	Drive      DriveReader
	PublicURL  string
	SigningKey string
}

func (o DownloadOptions) Validate() error {
	if o.Drive == nil && o.PublicURL == "" && o.SigningKey == "" {
		return nil
	}
	u, err := url.Parse(o.PublicURL)
	valid := err == nil && u.User == nil && u.RawQuery == "" && u.Fragment == "" && (u.Path == "" || u.Path == "/")
	if valid {
		ip := net.ParseIP(u.Hostname())
		valid = validHTTPS(o.PublicURL) || (u.Scheme == "http" && ip != nil && ip.IsLoopback())
	}
	if !valid || o.Drive == nil || len(o.SigningKey) < 32 {
		return fmt.Errorf("Drive downloads require a client, public API origin and a separate signing key of at least 32 characters")
	}
	return nil
}

type downloadClaims struct {
	ID      string `json:"id"`
	FileID  string `json:"fileId"`
	SHA256  string `json:"sha256"`
	Bytes   int64  `json:"bytes"`
	Expires int64  `json:"expires"`
}

func (o DownloadOptions) sign(c downloadClaims) string {
	b, _ := json.Marshal(c)
	payload := base64.RawURLEncoding.EncodeToString(b)
	m := hmac.New(sha256.New, []byte(o.SigningKey))
	m.Write([]byte("ncade-drive-download-v1." + payload))
	return payload + "." + base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

func (o DownloadOptions) verify(raw, id string, now time.Time) (downloadClaims, bool) {
	var c downloadClaims
	if len(raw) > 2048 {
		return c, false
	}
	payload, signature, ok := strings.Cut(raw, ".")
	if !ok {
		return c, false
	}
	sig, err := base64.RawURLEncoding.DecodeString(signature)
	if err != nil {
		return c, false
	}
	m := hmac.New(sha256.New, []byte(o.SigningKey))
	m.Write([]byte("ncade-drive-download-v1." + payload))
	if !hmac.Equal(sig, m.Sum(nil)) {
		return c, false
	}
	b, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil || json.Unmarshal(b, &c) != nil {
		return c, false
	}
	return c, c.ID == id && c.Expires > now.Unix() && c.Expires <= now.Add(24*time.Hour).Unix()
}

func matchesDrive(a ArtifactInput, f drive.File) bool {
	return a.Bytes == f.Size && (f.SHA256 == "" || a.SHA256 == f.SHA256)
}

func approved(a Artifact) bool {
	return a.PermissionStatus == "approved"
}

func mountDownloads(admin *http.ServeMux, store artifactStore, o DownloadOptions) http.Handler {
	admin.HandleFunc("GET /v1/admin/drive/files/{fileId}", func(w http.ResponseWriter, r *http.Request) {
		if o.Drive == nil {
			problem(w, 503, "Drive downloads are not configured")
			return
		}
		f, err := o.Drive.Inspect(r.Context(), r.PathValue("fileId"))
		if err != nil {
			problem(w, 404, "Drive file unavailable in the configured folder")
			return
		}
		respond(w, 200, map[string]any{"fileId": f.ID, "filename": f.Name, "bytes": f.Size, "sha256": f.SHA256, "url": "https://drive.google.com/file/d/" + f.ID + "/view"})
	})
	ticketHandler := func(w http.ResponseWriter, r *http.Request) {
		if o.Drive == nil {
			problem(w, 503, "Drive downloads are not configured")
			return
		}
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
		if !approved(a) {
			problem(w, 403, "artifact is not approved for download")
			return
		}
		fileID, err := drive.FileID(a.URL)
		if err != nil {
			problem(w, 400, "artifact does not use Google Drive")
			return
		}
		f, err := o.Drive.Inspect(r.Context(), fileID)
		if err != nil {
			problem(w, 502, "Drive file unavailable in the configured folder")
			return
		}
		if !matchesDrive(a.ArtifactInput, f) {
			problem(w, 409, "Drive content differs from catalog metadata")
			return
		}
		expires := time.Now().UTC().Add(24 * time.Hour).Truncate(time.Second)
		ticket := o.sign(downloadClaims{a.ID, fileID, a.SHA256, a.Bytes, expires.Unix()})
		respond(w, 200, map[string]any{"url": strings.TrimRight(o.PublicURL, "/") + "/v1/downloads/artifacts/" + a.ID + "?ticket=" + ticket, "expiresAt": expires, "bytes": a.Bytes, "sha256": a.SHA256})
	}
	admin.HandleFunc("POST /v1/admin/artifacts/{id}/download-ticket", ticketHandler)
	admin.HandleFunc("POST /v1/operator/artifacts/{id}/download-ticket", ticketHandler)

	downloads := http.NewServeMux()
	slots := make(chan struct{}, 4)
	downloads.HandleFunc("GET /v1/downloads/artifacts/{id}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		if o.Drive == nil {
			problem(w, 503, "Drive downloads are not configured")
			return
		}
		id, err := uuid.Parse(r.PathValue("id"))
		if err != nil {
			problem(w, 400, "invalid artifact id")
			return
		}
		claims, ok := o.verify(r.URL.Query().Get("ticket"), id.String(), time.Now())
		if !ok {
			problem(w, 401, "valid artifact download ticket required")
			return
		}
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		default:
			w.Header().Set("Retry-After", "5")
			problem(w, 503, "download capacity reached")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Minute)
		defer cancel()
		preflight, done := context.WithTimeout(ctx, 15*time.Second)
		defer done()
		a, err := store.GetArtifact(preflight, id.String())
		if err != nil {
			storeError(w, err)
			return
		}
		fileID, err := drive.FileID(a.URL)
		if err != nil || !approved(a) || claims.FileID != fileID || claims.SHA256 != a.SHA256 || claims.Bytes != a.Bytes {
			problem(w, 403, "artifact download permission changed")
			return
		}
		f, err := o.Drive.Inspect(preflight, fileID)
		if err != nil {
			problem(w, 502, "Drive file unavailable in the configured folder")
			return
		}
		if !matchesDrive(a.ArtifactInput, f) {
			problem(w, 409, "Drive content differs from catalog metadata")
			return
		}
		done()
		start, end, err := downloadRange(r.Header.Get("Range"), a.Bytes)
		if err != nil {
			w.Header().Set("Content-Range", fmt.Sprintf("bytes */%d", a.Bytes))
			problem(w, 416, "expected one satisfiable byte range")
			return
		}
		length := end - start + 1
		status := http.StatusOK
		contentRange := ""
		byteRange := ""
		if r.Header.Get("Range") != "" {
			status = http.StatusPartialContent
			contentRange = fmt.Sprintf("bytes %d-%d/%d", start, end, a.Bytes)
			byteRange = fmt.Sprintf("bytes=%d-%d", start, end)
		}
		var resp *http.Response
		if r.Method != http.MethodHead {
			resp, err = o.Drive.Open(ctx, fileID, byteRange)
			if err != nil {
				problem(w, 502, "Drive download failed")
				return
			}
			defer resp.Body.Close()
			if resp.StatusCode != status || (resp.ContentLength >= 0 && resp.ContentLength != length) || (status == http.StatusPartialContent && resp.Header.Get("Content-Range") != contentRange) {
				problem(w, 502, "Drive returned unexpected content bounds")
				return
			}
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", `attachment; filename="`+a.ID+"."+a.Format+`"`)
		w.Header().Set("Content-Length", strconv.FormatInt(length, 10))
		w.Header().Set("Accept-Ranges", "bytes")
		w.Header().Set("ETag", `"`+a.SHA256+`"`)
		if contentRange != "" {
			w.Header().Set("Content-Range", contentRange)
		}
		// Override only this response's ordinary JSON timeout. The context caps
		// total time; refreshing the write deadline caps a stalled reader.
		controller := http.NewResponseController(w)
		_ = controller.SetWriteDeadline(time.Now().Add(30 * time.Second))
		w.WriteHeader(status)
		if r.Method == http.MethodHead {
			return
		}
		if _, err = io.CopyN(&downloadWriter{w, controller}, resp.Body, length); err != nil {
			panic(http.ErrAbortHandler)
		}
	})
	return downloads
}

type downloadWriter struct {
	w          http.ResponseWriter
	controller *http.ResponseController
}

func (w *downloadWriter) Write(p []byte) (int, error) {
	_ = w.controller.SetWriteDeadline(time.Now().Add(30 * time.Second))
	n, err := w.w.Write(p)
	if err == nil {
		err = w.controller.Flush()
		if err == http.ErrNotSupported {
			err = nil
		}
	}
	return n, err
}

func downloadRange(raw string, size int64) (int64, int64, error) {
	if raw == "" {
		return 0, size - 1, nil
	}
	startText, endText, ok := strings.Cut(strings.TrimPrefix(raw, "bytes="), "-")
	start, err := strconv.ParseInt(startText, 10, 64)
	end := size - 1
	if !strings.HasPrefix(raw, "bytes=") || !ok || err != nil || start < 0 || start >= size {
		return 0, 0, fmt.Errorf("invalid range")
	}
	if endText != "" {
		end, err = strconv.ParseInt(endText, 10, 64)
	}
	if err != nil || end < start {
		return 0, 0, fmt.Errorf("invalid range")
	}
	if end >= size {
		end = size - 1
	}
	return start, end, nil
}
