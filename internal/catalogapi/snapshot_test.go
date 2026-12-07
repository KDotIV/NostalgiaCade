package catalogapi

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSnapshotModePreventsWritesAndRemoteDelivery(t *testing.T) {
	operator := strings.Repeat("o", 64)
	id := "00000000-0000-0000-0000-000000000001"
	store := &downloadStore{artifact: Artifact{ID: id, PermissionStatus: "approved"}}
	h, err := newHandler(nil, store, Config{AdminToken: testToken, AdminSubject: "local", OperatorToken: operator, ReadOnlySnapshot: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, token := range []string{testToken, operator} {
		for _, request := range []struct{ method, path string }{
			{"POST", "/v1/admin/artifacts"},
			{"POST", "/v1/admin/emulators/refresh"},
			{"GET", "/v1/catalog/emulators"},
			{"GET", "/v1/admin/drive/files/anything"},
			{"POST", "/v1/operator/artifacts/" + id + "/download-ticket"},
			{"POST", "/v1/admin/artifacts/" + id + "/download-ticket"},
			{"GET", "/v1/downloads/anything"},
		} {
			r := httptest.NewRequest(request.method, request.path, nil)
			r.Header.Set("Authorization", "Bearer "+token)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != 403 {
				t.Errorf("%s %s: got %d, want 403", request.method, request.path, w.Code)
			}
		}
	}
	if store.calls != 0 {
		t.Fatal("blocked request reached the store")
	}
	for _, token := range []string{"", operator} {
		r := httptest.NewRequest("GET", "/v1/catalog/artifacts/"+id, nil)
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		expected := 200
		if token == "" {
			expected = 401
		}
		if w.Code != expected {
			t.Errorf("catalog read: got %d, want %d", w.Code, expected)
		}
	}
}
