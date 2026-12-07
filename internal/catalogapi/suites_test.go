package catalogapi

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/KdotIV/NostalgiaCade/internal/suiteplan"
)

type suiteFixtureStore struct {
	fakeStore
	suiteCalls int
	publisher  string
	envelope   suiteplan.Envelope
}

func (s *suiteFixtureStore) InstallableSuites(context.Context) ([]suiteplan.Summary, error) {
	s.suiteCalls++
	return []suiteplan.Summary{{ReleaseID: "00000000-0000-0000-0000-000000000001", Name: "Synthetic", GenreID: "racing", Version: 1, GameCount: 1}}, nil
}
func (s *suiteFixtureStore) SuitePlan(context.Context, string) (suiteplan.Envelope, error) {
	s.suiteCalls++
	return s.envelope, nil
}
func (s *suiteFixtureStore) PublishSuite(_ context.Context, _ string, _ string, subject string) (suiteplan.Envelope, error) {
	s.suiteCalls++
	s.publisher = subject
	return s.envelope, nil
}

func TestSuiteRoutesAuthorizationAndSnapshotBoundary(t *testing.T) {
	id := "00000000-0000-0000-0000-000000000001"
	operator := strings.Repeat("o", 64)
	store := &suiteFixtureStore{}
	for _, snapshot := range []bool{false, true} {
		h, err := newHandler(nil, store, Config{AdminToken: testToken, AdminSubject: "trusted-publisher", OperatorToken: operator, ReadOnlySnapshot: snapshot}, DownloadOptions{Drive: &fakeDrive{}, PublicURL: "https://api.example.org", SigningKey: strings.Repeat("s", 64)})
		if err != nil {
			t.Fatal(err)
		}
		for _, tc := range []struct {
			method, path, token, body string
			status                    int
		}{
			{"GET", "/v1/catalog/installable-suites", operator, "", 200},
			{"GET", "/v1/catalog/suite-releases/" + id + "/plan", operator, "", 200},
			{"GET", "/v1/catalog/installable-suites", "", "", 401},
			{"POST", "/v1/admin/suite-releases/" + id + "/publish", operator, "{}", 403},
			{"POST", "/v1/admin/suite-releases/" + id + "/publish", testToken, "{}", 200},
			{"POST", "/v1/admin/suite-releases/" + id + "/publish", testToken, `{"role":"admin"}`, 400},
			{"POST", "/v1/admin/suite-releases/" + id + "/publish", testToken, `{} {}`, 400},
			{"GET", "/v1/catalog/suite-releases/not-a-uuid/plan", operator, "", 400},
		} {
			expected := tc.status
			if snapshot && tc.token != "" {
				expected = 403
			}
			before := store.suiteCalls
			r := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			r.Header.Set("Authorization", "Bearer "+tc.token)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != expected {
				t.Fatalf("snapshot=%v %s %s got %d want %d", snapshot, tc.method, tc.path, w.Code, expected)
			}
			if expected >= 400 && store.suiteCalls != before {
				t.Fatal("denied/invalid request reached suite store")
			}
		}
	}
	if store.publisher != "trusted-publisher" {
		t.Fatal("caller selected publisher identity")
	}
	h, _ := newHandler(nil, store, Config{AdminToken: testToken, AdminSubject: "admin", OperatorToken: operator})
	r := httptest.NewRequest("POST", "/v1/admin/suite-releases/"+id+"/publish", nil)
	r.Header.Set("Authorization", "Bearer "+testToken)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 503 {
		t.Fatal("publication allowed without host signing key")
	}
	var body map[string]any
	if json.Unmarshal(w.Body.Bytes(), &body) != nil {
		t.Fatal("error response is not JSON")
	}
}
