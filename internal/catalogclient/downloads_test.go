package catalogclient

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestFirmwareRequiresAuthenticatedMetadataAndScopedTicket(t *testing.T) {
	const id = "cec05e9d-0890-4a34-933d-0575d6f5559c"
	token := strings.Repeat("t", 32)
	var origin string
	badTicket := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			http.Error(w, "unauthorized", 401)
			return
		}
		switch r.URL.Path {
		case "/v1/operator/artifacts/" + id + "/download-ticket":
			host := origin
			if badTicket {
				host = "https://unexpected.example"
			}
			fmt.Fprintf(w, `{"url":%q,"expiresAt":%q}`, host+"/v1/downloads/artifacts/"+id+"?ticket=test", time.Now().Add(time.Hour).UTC().Format(time.RFC3339))
		case "/v1/catalog/artifacts/" + id:
			fmt.Fprintf(w, `{"id":%q,"kind":"firmware","sha256":%q,"bytes":1024,"format":"bin","url":"https://drive.google.com/private"}`, id, strings.Repeat("a", 64))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	origin = server.URL
	a, err := Firmware(context.Background(), origin, token, id)
	if err != nil || a.Bytes != 1024 || !strings.HasPrefix(a.URL, origin+"/v1/downloads/") {
		t.Fatal(a, err)
	}
	badTicket = true
	if _, err = Firmware(context.Background(), origin, token, id); err == nil {
		t.Fatal("accepted foreign ticket origin")
	}
	if _, err = APIResolver(origin, token)(context.Background(), "../other"); err == nil {
		t.Fatal("accepted path injection")
	}
}
