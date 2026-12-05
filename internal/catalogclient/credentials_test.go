package catalogclient

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCredentialOverridesAndRedaction(t *testing.T) {
	secret := strings.Repeat("secret", 8)
	for _, values := range []map[string]string{
		{"NCADE_CATALOG_API_URL": "https://other.example"},
		{"NCADE_CATALOG_API_TOKEN": secret},
		{"NCADE_CATALOG_API_URL": "http://other.example", "NCADE_CATALOG_API_TOKEN": secret},
		{"NCADE_CATALOG_API_URL": "https://example.org/path", "NCADE_CATALOG_API_TOKEN": secret},
	} {
		_, err := LoadCredentials(func(name string) string { return values[name] })
		if err == nil || strings.Contains(err.Error(), secret) {
			t.Fatal("invalid override accepted or secret leaked")
		}
	}
	c, err := LoadCredentials(func(name string) string {
		if name == "NCADE_CATALOG_API_URL" {
			return "https://example.org/"
		}
		if name == "NCADE_CATALOG_API_TOKEN" {
			return secret
		}
		return ""
	})
	if err != nil || c.URL() != "https://example.org" || c.Source() != "environment" {
		t.Fatal(c, err)
	}
	encoded, _ := json.Marshal(c)
	if strings.Contains(fmt.Sprintf("%v %+v %#v %s", c, c, c, encoded), secret) {
		t.Fatal("credential exposed by formatting")
	}
}

func TestCredentialCheckDoesNotFollowRedirect(t *testing.T) {
	called := false
	destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { called = true }))
	defer destination.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, destination.URL, 302) }))
	defer server.Close()
	c, _ := NewCredentials(server.URL, strings.Repeat("t", 32))
	if c.Check(context.Background()) == nil || called {
		t.Fatal("credential check followed redirect")
	}
}
