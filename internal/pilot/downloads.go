package pilot

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// APIResolver is used only by the operator process. The admin credential never
// enters a manifest, journal, desktop setting or command-line argument.
func APIResolver(baseURL, token string) func(context.Context, string) (string, error) {
	return func(ctx context.Context, id string) (string, error) {
		origin, err := url.Parse(strings.TrimRight(baseURL, "/"))
		if err != nil || origin.Host == "" || origin.User != nil || origin.RawQuery != "" || origin.Fragment != "" || origin.Path != "" || len(token) < 32 {
			return "", fmt.Errorf("Drive planning requires NCADE_CATALOG_API_URL and NCADE_CATALOG_API_TOKEN in the operator environment")
		}
		ip := net.ParseIP(origin.Hostname())
		if origin.Scheme != "https" && !(origin.Scheme == "http" && ip != nil && ip.IsLoopback()) {
			return "", fmt.Errorf("catalog API requires HTTPS except on loopback")
		}
		client := &http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		r, err := http.NewRequestWithContext(ctx, http.MethodPost, origin.String()+"/v1/admin/artifacts/"+id+"/download-ticket", nil)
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
