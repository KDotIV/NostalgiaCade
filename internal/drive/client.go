// Package drive reads private binary artifacts from one configured Drive folder.
// It never sends Google credentials to a cabinet or follows download redirects.
package drive

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/jwt"
)

var ErrUnavailable = errors.New("Drive file unavailable in the configured folder")
var identifier = regexp.MustCompile(`^[A-Za-z0-9_-]{10,200}$`)

func ValidID(id string) bool { return identifier.MatchString(id) }

// FileID accepts common sharing URLs, but never a folder, credential or arbitrary
// Google API endpoint. Stored URLs are normalized before insertion.
func FileID(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host != "drive.google.com" || u.User != nil || u.Fragment != "" {
		return "", fmt.Errorf("expected a Google Drive file sharing URL")
	}
	var id string
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) >= 3 && len(parts) <= 4 && parts[0] == "file" && parts[1] == "d" && (len(parts) == 3 || parts[3] == "view") {
		id = parts[2]
	} else if u.Path == "/open" || u.Path == "/uc" {
		id = u.Query().Get("id")
	}
	if !ValidID(id) {
		return "", fmt.Errorf("expected a Google Drive file ID, not a folder link")
	}
	return id, nil
}

func IsURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && strings.EqualFold(u.Hostname(), "drive.google.com")
}

type File struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	MimeType     string   `json:"mimeType"`
	Size         int64    `json:"size,string"`
	SHA256       string   `json:"sha256Checksum"`
	Parents      []string `json:"parents"`
	Trashed      bool     `json:"trashed"`
	Capabilities struct {
		CanDownload bool `json:"canDownload"`
	} `json:"capabilities"`
}

type Client struct {
	http             *http.Client
	folder, endpoint string
}

func New(ctx context.Context, credentialsJSON, folder string) (*Client, error) {
	if !ValidID(folder) {
		return nil, fmt.Errorf("NCADE_DRIVE_FOLDER_ID must be a Drive folder ID")
	}
	var key struct {
		Type     string `json:"type"`
		Email    string `json:"client_email"`
		Key      string `json:"private_key"`
		KeyID    string `json:"private_key_id"`
		TokenURI string `json:"token_uri"`
	}
	if json.Unmarshal([]byte(credentialsJSON), &key) != nil || key.Type != "service_account" || !strings.HasSuffix(key.Email, ".iam.gserviceaccount.com") || key.Key == "" || key.TokenURI != "https://oauth2.googleapis.com/token" {
		return nil, fmt.Errorf("invalid Drive service account configuration")
	}
	// Token refresh has its own bounded transport and the service lifetime, not
	// the context of whichever request happened to need a refresh first.
	base := &http.Client{Timeout: 20 * time.Second, CheckRedirect: denyRedirect}
	tokenCtx := context.WithValue(ctx, oauth2.HTTPClient, base)
	config := jwt.Config{Email: key.Email, PrivateKey: []byte(key.Key), PrivateKeyID: key.KeyID, TokenURL: key.TokenURI, Scopes: []string{"https://www.googleapis.com/auth/drive.readonly"}}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.ResponseHeaderTimeout = 20 * time.Second
	transport.DisableCompression = true
	client := &http.Client{Transport: &oauth2.Transport{Source: config.TokenSource(tokenCtx), Base: transport}, CheckRedirect: denyRedirect}
	return &Client{http: client, folder: folder, endpoint: "https://www.googleapis.com/drive/v3/files/"}, nil
}

func denyRedirect(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }

func (c *Client) metadata(ctx context.Context, id string) (File, error) {
	var f File
	if !ValidID(id) {
		return f, ErrUnavailable
	}
	u := c.endpoint + id + "?supportsAllDrives=true&fields=id,name,mimeType,size,sha256Checksum,parents,trashed,capabilities(canDownload)"
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return f, ErrUnavailable
	}
	resp, err := c.http.Do(r)
	if err != nil {
		return f, ErrUnavailable
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(resp.Body, 64*1024)).Decode(&f) != nil || f.ID != id || f.Trashed {
		return File{}, ErrUnavailable
	}
	return f, nil
}

// Inspect checks ancestry on each request, so removing a file from the allowed
// folder revokes access. Shortcuts and native Google documents are not payloads.
func (c *Client) Inspect(ctx context.Context, id string) (File, error) {
	f, err := c.metadata(ctx, id)
	if err != nil {
		return File{}, err
	}
	if strings.HasPrefix(f.MimeType, "application/vnd.google-apps.") || !f.Capabilities.CanDownload || f.Size <= 0 {
		return File{}, ErrUnavailable
	}
	parents := f.Parents
	seen := map[string]bool{id: true}
	for depth := 0; depth < 32 && len(parents) == 1; depth++ {
		parent := parents[0]
		if parent == c.folder {
			return f, nil
		}
		if seen[parent] {
			break
		}
		seen[parent] = true
		p, err := c.metadata(ctx, parent)
		if err != nil || p.MimeType != "application/vnd.google-apps.folder" {
			break
		}
		parents = p.Parents
	}
	return File{}, ErrUnavailable
}

// Open must follow Inspect and catalog authorization. Its errors intentionally
// exclude OAuth responses, Google response bodies and credential-bearing URLs.
func (c *Client) Open(ctx context.Context, id, byteRange string) (*http.Response, error) {
	if !ValidID(id) {
		return nil, ErrUnavailable
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, c.endpoint+id+"?alt=media&supportsAllDrives=true", nil)
	if err != nil {
		return nil, ErrUnavailable
	}
	if byteRange != "" {
		r.Header.Set("Range", byteRange)
	}
	resp, err := c.http.Do(r)
	if err != nil {
		return nil, ErrUnavailable
	}
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		resp.Body.Close()
		return nil, ErrUnavailable
	}
	return resp, nil
}
