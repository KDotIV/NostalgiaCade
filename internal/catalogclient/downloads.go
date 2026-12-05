package catalogclient

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/KdotIV/NostalgiaCade/internal/emucatalog"
	"github.com/google/uuid"
)

// APIResolver is used only by the operator process. The API credential never
// enters a manifest, journal, desktop setting or command-line argument.
func APIResolver(baseURL, token string) func(context.Context, string) (string, error) {
	return func(ctx context.Context, id string) (string, error) {
		if _, err := uuid.Parse(id); err != nil {
			return "", fmt.Errorf("invalid catalog artifact ID")
		}
		credentials, err := NewCredentials(baseURL, token)
		if err != nil {
			return "", err
		}
		origin, _ := url.Parse(credentials.origin)
		client := &http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		r, err := http.NewRequestWithContext(ctx, http.MethodPost, origin.String()+"/v1/operator/artifacts/"+id+"/download-ticket", nil)
		if err != nil {
			return "", fmt.Errorf("invalid catalog ticket request")
		}
		r.Header.Set("Authorization", "Bearer "+token)
		response, err := client.Do(r)
		if err != nil {
			return "", fmt.Errorf("catalog download-ticket request failed")
		}
		defer response.Body.Close()
		if response.StatusCode != http.StatusOK {
			return "", fmt.Errorf("catalog download-ticket request returned %d", response.StatusCode)
		}
		var ticket struct {
			URL     string    `json:"url"`
			Expires time.Time `json:"expiresAt"`
		}
		if json.NewDecoder(io.LimitReader(response.Body, 8192)).Decode(&ticket) != nil {
			return "", fmt.Errorf("invalid catalog download ticket")
		}
		u, err := url.Parse(ticket.URL)
		if err != nil || u.Scheme != origin.Scheme || u.Host != origin.Host || u.User != nil || u.Fragment != "" || u.Path != "/v1/downloads/artifacts/"+id || u.Query().Get("ticket") == "" || !ticket.Expires.After(time.Now()) {
			return "", fmt.Errorf("catalog download ticket has an unexpected origin or expiry")
		}
		return ticket.URL, nil
	}
}

// Firmware resolves catalog metadata and a short-lived download capability.
// Neither the API token nor private Drive credentials leave this client.
func Firmware(ctx context.Context, baseURL, token, id string) (FirmwareArtifact, error) {
	var artifact FirmwareArtifact
	ticket, err := APIResolver(baseURL, token)(ctx, id)
	if err != nil {
		return artifact, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(baseURL, "/")+"/v1/catalog/artifacts/"+id, nil)
	if err != nil {
		return artifact, fmt.Errorf("invalid firmware metadata request")
	}
	request.Header.Set("Authorization", "Bearer "+token)
	client := &http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Do(request)
	if err != nil {
		return artifact, fmt.Errorf("firmware metadata request failed")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return artifact, fmt.Errorf("firmware metadata request returned %d", response.StatusCode)
	}
	if json.NewDecoder(io.LimitReader(response.Body, 16384)).Decode(&artifact) != nil || artifact.ID != id || artifact.Kind != "firmware" {
		return FirmwareArtifact{}, fmt.Errorf("catalog artifact must identify firmware")
	}
	artifact.URL = ticket
	return artifact, nil
}

type FirmwareArtifact struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"`
	URL    string `json:"url"`
	SHA256 string `json:"sha256"`
	Bytes  int64  `json:"bytes"`
	Format string `json:"format"`
}

func Emulators(ctx context.Context, baseURL, token string) (emucatalog.Catalog, error) {
	var catalog emucatalog.Catalog
	credentials, err := NewCredentials(baseURL, token)
	if err != nil {
		return catalog, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, credentials.origin+"/v1/catalog/emulators", nil)
	if err != nil {
		return catalog, fmt.Errorf("invalid emulator catalog request")
	}
	request.Header.Set("Authorization", "Bearer "+token)
	client := &http.Client{Timeout: 130 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Do(request)
	if err != nil {
		return catalog, fmt.Errorf("emulator catalog request failed")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return catalog, fmt.Errorf("emulator catalog request returned %d", response.StatusCode)
	}
	return emucatalog.Read(response.Body)
}
