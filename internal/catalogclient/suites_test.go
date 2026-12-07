package catalogclient

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/KdotIV/NostalgiaCade/internal/emucatalog"
	"github.com/KdotIV/NostalgiaCade/internal/gamemetadata"
	"github.com/KdotIV/NostalgiaCade/internal/suiteplan"
)

const clientRelease = "e5ce3b4d-f708-4120-b4e7-cd9493e62414"
const clientArtifact = "36bf5310-7d7d-47f3-a581-08c80684d06e"

func clientSuite(t *testing.T) suiteplan.Envelope {
	t.Helper()
	var pkg emucatalog.Package
	for _, p := range emucatalog.Builtin().Packages {
		if p.Slug == "dolphin" {
			pkg = p
		}
	}
	editionID := "97b17bf6-7cac-4b6a-958d-ac84eb538f51"
	p := suiteplan.Plan{Version: 1, ReleaseID: clientRelease, SuiteID: "a2bb43d8-9bb4-49cb-bc1c-dbfc754f9a23", Name: "Test racing suite", GenreID: "racing", ReleaseVersion: 1,
		Emulators: []emucatalog.Package{pkg}, Games: []suiteplan.Game{{ID: "test-game", EditionID: editionID, Title: "Test game", EmulatorID: "dolphin", EmulatorReleaseID: "8314ac47-9b58-43f6-8f0a-7ad6e54439b2",
			Metadata: gamemetadata.Details{EditionID: editionID, Platform: "gamecube"}, Source: suiteplan.Source{Kind: "ticket", ArtifactID: clientArtifact, ProviderFileID: "syntheticDriveFile12345", Filename: "test.iso", Format: "iso", SHA256: strings.Repeat("a", 64), Bytes: 4}}}}
	envelope, err := suiteplan.Sign(p, strings.Repeat("test-signing-key-", 4))
	if err != nil {
		t.Fatal(err)
	}
	return envelope
}

func TestOperatorSuiteClientReadsSignedExactRelease(t *testing.T) {
	envelope := clientSuite(t)
	key := strings.Repeat("operator-key-", 4)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+key || r.Method != http.MethodGet {
			http.Error(w, "denied", http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/v1/catalog/installable-suites":
			_ = json.NewEncoder(w).Encode([]suiteplan.Summary{envelope.Plan.Summary()})
		case "/v1/catalog/suite-releases/" + clientRelease + "/plan":
			_ = json.NewEncoder(w).Encode(envelope)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	c, _ := NewCredentials(server.URL, key)
	suites, err := c.Suites(context.Background())
	if err != nil || len(suites) != 1 || suites[0].ReleaseID != clientRelease {
		t.Fatal("suite menu did not preserve release identity", err)
	}
	plan, err := c.SuitePlan(context.Background(), clientRelease)
	if err != nil || plan.SHA256 != envelope.SHA256 || plan.Plan.Games[0].Source.ArtifactID != clientArtifact {
		t.Fatal("signed plan did not preserve artifact identity", err)
	}
	encoded, _ := json.Marshal(plan)
	if strings.Contains(string(encoded), key) {
		t.Fatal("operator key entered installation data")
	}
}

func TestSuiteClientRejectsMalformedOrChangedPlans(t *testing.T) {
	envelope := clientSuite(t)
	body, _ := json.Marshal(envelope)
	changed := envelope
	changed.SHA256 = strings.Repeat("0", 64)
	changedBody, _ := json.Marshal(changed)
	wrongRelease := envelope.Plan
	wrongRelease.ReleaseID = "7da2de0d-4291-4765-901e-aae2bb97086d"
	wrong, _ := suiteplan.Sign(wrongRelease, strings.Repeat("other-key-", 4))
	wrongBody, _ := json.Marshal(wrong)
	for name, payload := range map[string][]byte{
		"integrity mismatch":       changedBody,
		"different signed release": wrongBody,
		"trailing JSON":            append(append([]byte(nil), body...), []byte(` {}`)...),
		"unknown field":            []byte(`{"plan":{},"unexpected":true}`),
		"oversized":                []byte(strings.Repeat(" ", suiteResponseLimit+1)),
	} {
		t.Run(name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(payload) }))
			defer server.Close()
			c, _ := NewCredentials(server.URL, strings.Repeat("k", 32))
			if _, err := c.SuitePlan(context.Background(), clientRelease); err == nil {
				t.Fatal("accepted invalid frozen plan")
			}
		})
	}
}

func TestSuiteClientRejectsUnboundedOrDuplicateMenu(t *testing.T) {
	summary := clientSuite(t).Plan.Summary()
	for name, summaries := range map[string][]suiteplan.Summary{
		"duplicate":        {summary, summary},
		"too many":         make([]suiteplan.Summary, 101),
		"invalid counts":   {{ReleaseID: clientRelease, Name: "Invalid", GenreID: "racing", Version: 1, GameCount: 1, ImportCount: 2}},
		"terminal control": {{ReleaseID: clientRelease, Name: "Invalid\x1b[2J", GenreID: "racing", Version: 1, GameCount: 1}},
	} {
		t.Run(name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _ = json.NewEncoder(w).Encode(summaries) }))
			defer server.Close()
			c, _ := NewCredentials(server.URL, strings.Repeat("k", 32))
			if _, err := c.Suites(context.Background()); err == nil {
				t.Fatal("accepted invalid menu")
			}
		})
	}
}

func TestPinnedGameTicketValidationAndRefresh(t *testing.T) {
	key, hash := strings.Repeat("operator-", 5), strings.Repeat("a", 64)
	for _, mutation := range []string{"valid", "changed hash", "changed bytes", "expired", "too far", "foreign origin", "wrong artifact", "extra query", "duplicate ticket"} {
		t.Run(mutation, func(t *testing.T) {
			var origin string
			var issued atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != "/v1/operator/artifacts/"+clientArtifact+"/download-ticket" || r.Header.Get("Authorization") != "Bearer "+key {
					http.Error(w, "denied", http.StatusUnauthorized)
					return
				}
				ticketURL := fmt.Sprintf("%s/v1/downloads/artifacts/%s?ticket=capability-%d", origin, clientArtifact, issued.Add(1))
				bytes, digest, expiry := int64(4), hash, time.Now().UTC().Add(time.Hour)
				switch mutation {
				case "changed hash":
					digest = strings.Repeat("b", 64)
				case "changed bytes":
					bytes = 5
				case "expired":
					expiry = time.Now().Add(-time.Second)
				case "too far":
					expiry = time.Now().Add(48 * time.Hour)
				case "foreign origin":
					ticketURL = "https://foreign.example/v1/downloads/artifacts/" + clientArtifact + "?ticket=private"
				case "wrong artifact":
					ticketURL = origin + "/v1/downloads/artifacts/7da2de0d-4291-4765-901e-aae2bb97086d?ticket=private"
				case "extra query":
					ticketURL += "&operatorKey=private"
				case "duplicate ticket":
					ticketURL += "&ticket=second"
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"url": ticketURL, "expiresAt": expiry, "bytes": bytes, "sha256": digest})
			}))
			defer server.Close()
			origin = server.URL
			c, _ := NewCredentials(origin, key)
			first, err := c.GameTicket(context.Background(), clientArtifact, hash, 4)
			if mutation == "valid" {
				if err != nil {
					t.Fatal(err)
				}
				second, err := c.GameTicket(context.Background(), clientArtifact, hash, 4)
				if err != nil || first == second || issued.Load() != 2 {
					t.Fatal("ticket was not refreshed for pinned content", err)
				}
			} else if err == nil || first != "" || strings.Contains(err.Error(), "private") || strings.Contains(err.Error(), key) {
				t.Fatal("accepted invalid capability or disclosed private data")
			}
		})
	}
}

func TestSuiteRequestsRejectRedirectsAndRedactFailures(t *testing.T) {
	var leaked atomic.Bool
	destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { leaked.Store(true) }))
	defer destination.Close()
	key := strings.Repeat("private-operator-key-", 3)
	for _, status := range []int{302, 401, 403, 404, 409, 500, 503} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Location", destination.URL)
				w.WriteHeader(status)
				_, _ = fmt.Fprint(w, key+"?ticket=private-response")
			}))
			defer server.Close()
			c, _ := NewCredentials(server.URL, key)
			_, err := c.Suites(context.Background())
			if err == nil || strings.Contains(err.Error(), key) || strings.Contains(err.Error(), "private-response") || leaked.Load() {
				t.Fatal("request redirected or disclosed an error body")
			}
			if _, err := c.SuitePlan(context.Background(), "../other"); err == nil {
				t.Fatal("accepted path injection")
			}
			if _, err := c.GameTicket(context.Background(), clientArtifact, "bad", 4); err == nil {
				t.Fatal("accepted invalid expected hash")
			}
		})
	}
}
