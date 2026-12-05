package catalogclient

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/KdotIV/NostalgiaCade/internal/emucatalog"
)

const DefaultURL = "https://ncade-catalog-api-qa.azurewebsites.net"

var ErrCredentialsMissing = errors.New("catalog API credentials are not configured; run ncade api configure")

// Credentials stays in the operator process. Its secret is deliberately neither
// exported nor serialized and must never be placed in a manifest or child env.
type Credentials struct {
	origin, token, source string
}

func (c Credentials) URL() string      { return c.origin }
func (c Credentials) Source() string   { return c.source }
func (c Credentials) String() string   { return c.origin + " (" + c.source + ")" }
func (c Credentials) GoString() string { return c.String() }

func NewCredentials(baseURL, token string) (Credentials, error) {
	origin, err := url.Parse(strings.TrimRight(baseURL, "/"))
	if err != nil || origin.Host == "" || origin.User != nil || origin.RawQuery != "" || origin.ForceQuery || origin.Fragment != "" || origin.Path != "" || len(token) < 32 || strings.ContainsAny(token, " \t\r\n") {
		return Credentials{}, fmt.Errorf("supply an API origin URL and a key of at least 32 characters without whitespace")
	}
	ip := net.ParseIP(origin.Hostname())
	if origin.Scheme != "https" && !(origin.Scheme == "http" && ip != nil && ip.IsLoopback()) {
		return Credentials{}, fmt.Errorf("catalog API requires HTTPS except on loopback")
	}
	return Credentials{origin: origin.String(), token: token}, nil
}

// Environment overrides must supply both values. Never pair an overridden URL
// with a saved secret, or silently fall back after an explicit override fails.
func LoadCredentials(getenv func(string) string) (Credentials, error) {
	baseURL, token := getenv("NCADE_CATALOG_API_URL"), getenv("NCADE_CATALOG_API_TOKEN")
	if baseURL != "" || token != "" {
		if baseURL == "" || token == "" {
			return Credentials{}, fmt.Errorf("set both NCADE_CATALOG_API_URL and NCADE_CATALOG_API_TOKEN, or clear both to use saved credentials")
		}
		c, err := NewCredentials(baseURL, token)
		c.source = "environment"
		return c, err
	}
	return loadSavedCredentials(getenv("LOCALAPPDATA"))
}

func (c Credentials) Save() error { return saveCredentials(os.Getenv("LOCALAPPDATA"), c) }

// Check verifies authentication without triggering emulator refresh/downloads.
func (c Credentials) Check(ctx context.Context) error {
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, c.origin+"/v1/catalog/genres", nil)
	if err != nil {
		return fmt.Errorf("invalid catalog connection")
	}
	r.Header.Set("Authorization", "Bearer "+c.token)
	client := &http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Do(r)
	if err != nil {
		return fmt.Errorf("catalog connection failed; check the API URL and network access")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("catalog access returned %d; check the operator key and API IP allowlist", response.StatusCode)
	}
	return nil
}

func (c Credentials) Emulators(ctx context.Context) (emucatalog.Catalog, error) {
	return Emulators(ctx, c.origin, c.token)
}
func (c Credentials) Firmware(ctx context.Context, id string) (FirmwareArtifact, error) {
	return Firmware(ctx, c.origin, c.token, id)
}
func (c Credentials) Resolver() func(context.Context, string) (string, error) {
	return APIResolver(c.origin, c.token)
}
