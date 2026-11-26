package drive

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestURLParsing(t *testing.T) {
	for _, raw := range []string{"https://drive.google.com/file/d/file_123456789/view?usp=sharing", "https://drive.google.com/uc?export=download&id=file_123456789", "https://drive.google.com/open?id=file_123456789"} {
		if id, err := FileID(raw); err != nil || id != "file_123456789" {
			t.Fatal(raw, err)
		}
	}
	for _, raw := range []string{"https://drive.google.com/drive/folders/folder123456", "https://evil.example/file/d/file_123456789/view", "https://drive.google.com/file/d/../view", "https://drive.google.com@evil.example/uc?id=file_123456789", "https://drive.google.com/file/d/file_123456789/edit", "https://drive.google.com/file/d/file_123456789/view/extra"} {
		if _, err := FileID(raw); err == nil {
			t.Fatal("accepted", raw)
		}
	}
}

func TestFolderBoundaryAndRevocation(t *testing.T) {
	file := File{ID: "file_123456789", Name: "fixture.bin", MimeType: "application/octet-stream", Size: 4, Parents: []string{"child_12345678"}}
	file.Capabilities.CanDownload = true
	child := File{ID: "child_12345678", MimeType: "application/vnd.google-apps.folder", Parents: []string{"root_123456789"}}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimPrefix(r.URL.Path, "/")
		switch id {
		case file.ID:
			json.NewEncoder(w).Encode(file)
		case child.ID:
			json.NewEncoder(w).Encode(child)
		default:
			http.Error(w, "private provider detail", 404)
		}
	}))
	defer server.Close()
	c := &Client{http: server.Client(), folder: "root_123456789", endpoint: server.URL + "/"}
	if _, err := c.Inspect(context.Background(), file.ID); err != nil {
		t.Fatal(err)
	}
	child.Parents = []string{"other_12345678"}
	if _, err := c.Inspect(context.Background(), file.ID); err != ErrUnavailable {
		t.Fatal("outside folder accepted")
	}
	child.Parents = []string{"root_123456789"}
	for _, change := range []func(){func() { file.MimeType = "application/vnd.google-apps.shortcut" }, func() { file.MimeType = "application/octet-stream"; file.Trashed = true }, func() { file.Trashed = false; file.Capabilities.CanDownload = false }} {
		change()
		if _, err := c.Inspect(context.Background(), file.ID); err != ErrUnavailable {
			t.Fatal("unavailable file accepted")
		}
	}
}

func TestCredentialsCannotChooseTokenEndpoint(t *testing.T) {
	key := `{"type":"service_account","client_email":"demo@example.iam.gserviceaccount.com","private_key":"secret","token_uri":"https://attacker.example/token"}`
	if _, err := New(context.Background(), key, "root_123456789"); err == nil || strings.Contains(fmt.Sprint(err), "secret") {
		t.Fatal("unsafe OAuth configuration")
	}
}
