package catalogclient

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/KdotIV/NostalgiaCade/internal/suiteplan"
	"github.com/google/uuid"
)

const suiteResponseLimit = 4 * 1024 * 1024

var suiteIdentifier = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)
var contentDigest = regexp.MustCompile(`^[0-9a-f]{64}$`)

// CatalogError deliberately omits response bodies, credentials and request URLs.
// An API error may contain untrusted provider data or temporary capabilities.
type CatalogError struct {
	StatusCode int
}

func (e *CatalogError) Error() string {
	switch e.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden:
		return "catalog access denied; run api configure to verify the operator key and check the API access policy"
	case http.StatusNotFound:
		return "catalog release or route unavailable; ask the administrator to publish a suite and deploy the onboarding API"
	case http.StatusConflict:
		return "catalog release or artifact changed; installation stopped before accepting replacement content"
	case http.StatusServiceUnavailable:
		return "catalog service is not ready; retry after the administrator checks its catalog and download configuration"
	default:
		return fmt.Sprintf("catalog request returned HTTP %d; retry or contact the administrator", e.StatusCode)
	}
}

func (c Credentials) suiteJSON(ctx context.Context, method, path string, limit int64, result any) error {
	if _, err := NewCredentials(c.origin, c.token); err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(ctx, method, c.origin+path, nil)
	if err != nil {
		return fmt.Errorf("invalid catalog request")
	}
	request.Header.Set("Authorization", "Bearer "+c.token)
	request.Header.Set("Accept", "application/json")
	client := &http.Client{Timeout: 25 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Do(request)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("catalog connection failed; check network access and retry onboarding; saved credentials were not changed")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return &CatalogError{StatusCode: response.StatusCode}
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil || int64(len(body)) > limit {
		return fmt.Errorf("catalog response is incomplete or exceeds the supported size")
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if decoder.Decode(result) != nil {
		return fmt.Errorf("catalog returned an invalid response")
	}
	var trailing any
	if decoder.Decode(&trailing) != io.EOF {
		return fmt.Errorf("catalog returned unexpected trailing data")
	}
	return nil
}

func validReleaseID(id string) bool {
	parsed, err := uuid.Parse(id)
	return err == nil && parsed != uuid.Nil && parsed.String() == id
}

// Suites lists only the server's eligible, published releases. The client never
// converts an administrative draft listing into an installable menu.
func (c Credentials) Suites(ctx context.Context) ([]suiteplan.Summary, error) {
	var summaries []suiteplan.Summary
	if err := c.suiteJSON(ctx, http.MethodGet, "/v1/catalog/installable-suites", 256*1024, &summaries); err != nil {
		return nil, err
	}
	if len(summaries) > 100 {
		return nil, fmt.Errorf("catalog returned too many suite releases")
	}
	seen := map[string]bool{}
	for _, summary := range summaries {
		if !validReleaseID(summary.ReleaseID) || seen[summary.ReleaseID] || strings.TrimSpace(summary.Name) == "" || len(summary.Name) > 200 || strings.IndexFunc(summary.Name, unicode.IsControl) >= 0 || !suiteIdentifier.MatchString(summary.GenreID) || summary.Version < 1 || summary.GameCount < 1 || summary.GameCount > 100 || summary.ImportCount < 0 || summary.ImportCount > summary.GameCount {
			return nil, fmt.Errorf("catalog returned invalid suite metadata")
		}
		seen[summary.ReleaseID] = true
	}
	return summaries, nil
}

// SuitePlan verifies the frozen payload and exact release ID. The signer key is
// initially obtained from the authenticated HTTPS API; the CLI checkpoints this
// envelope for resume. This is not an independently provisioned offline trust root.
func (c Credentials) SuitePlan(ctx context.Context, releaseID string) (suiteplan.Envelope, error) {
	var envelope suiteplan.Envelope
	if !validReleaseID(releaseID) {
		return envelope, fmt.Errorf("invalid suite release ID")
	}
	if err := c.suiteJSON(ctx, http.MethodGet, "/v1/catalog/suite-releases/"+releaseID+"/plan", suiteResponseLimit, &envelope); err != nil {
		return suiteplan.Envelope{}, err
	}
	if envelope.Plan.ReleaseID != releaseID || envelope.Validate() != nil {
		return suiteplan.Envelope{}, fmt.Errorf("catalog suite plan failed identity, integrity or signature validation")
	}
	return envelope, nil
}

// GameTicket binds each short-lived capability to the artifact bytes frozen in
// the selected release. Never silently accept an updated artifact under its ID.
func (c Credentials) GameTicket(ctx context.Context, artifactID, sha256 string, size int64) (string, error) {
	if !validReleaseID(artifactID) || !contentDigest.MatchString(sha256) || size < 1 || size > 128*1024*1024*1024 {
		return "", fmt.Errorf("invalid pinned artifact identity")
	}
	var ticket struct {
		URL       string    `json:"url"`
		ExpiresAt time.Time `json:"expiresAt"`
		Bytes     int64     `json:"bytes"`
		SHA256    string    `json:"sha256"`
	}
	if err := c.suiteJSON(ctx, http.MethodPost, "/v1/operator/artifacts/"+artifactID+"/download-ticket", 16*1024, &ticket); err != nil {
		return "", err
	}
	origin, _ := url.Parse(c.origin)
	u, err := url.Parse(ticket.URL)
	if err != nil || u.Scheme != origin.Scheme || u.Host != origin.Host || u.User != nil || u.Fragment != "" || u.RawPath != "" || u.Path != "/v1/downloads/artifacts/"+artifactID || len(ticket.URL) > 8192 {
		return "", fmt.Errorf("catalog ticket has an unexpected origin or artifact identity")
	}
	query, err := url.ParseQuery(u.RawQuery)
	if err != nil || len(query) != 1 || len(query["ticket"]) != 1 || query.Get("ticket") == "" {
		return "", fmt.Errorf("catalog ticket has an invalid capability")
	}
	now := time.Now()
	if ticket.Bytes != size || ticket.SHA256 != sha256 || !ticket.ExpiresAt.After(now.Add(time.Minute)) || ticket.ExpiresAt.After(now.Add(24*time.Hour+time.Minute)) {
		return "", fmt.Errorf("catalog ticket does not match the pinned content or a usable expiry; retry onboarding")
	}
	return ticket.URL, nil
}
