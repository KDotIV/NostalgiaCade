package catalogapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/KdotIV/NostalgiaCade/internal/drive"
)

type downloadStore struct {
	artifact Artifact
	calls    int
}

func (s *downloadStore) GetArtifact(context.Context, string) (Artifact, error) {
	s.calls++
	return s.artifact, nil
}
func (s *downloadStore) CreateArtifact(_ context.Context, a ArtifactInput, _ string) (Artifact, error) {
	s.calls++
	s.artifact.ArtifactInput = a
	return s.artifact, nil
}

type fakeDrive struct {
	name        string
	size        int64
	checksum    string
	opened      int
	unavailable bool
	badRange    bool
}

func (d *fakeDrive) Inspect(context.Context, string) (drive.File, error) {
	if d.unavailable {
		return drive.File{}, drive.ErrUnavailable
	}
	return drive.File{ID: "file_123456789", Name: d.name, Size: d.size, SHA256: d.checksum}, nil
}
func (d *fakeDrive) Open(_ context.Context, _ string, byteRange string) (*http.Response, error) {
	d.opened++
	body := "test"
	status := 200
	header := http.Header{}
	if byteRange != "" {
		body = "es"
		status = 206
		header.Set("Content-Range", "bytes 1-2/4")
		if d.badRange {
			header.Set("Content-Range", "bytes 0-1/4")
		}
	}
	return &http.Response{StatusCode: status, Header: header, ContentLength: int64(len(body)), Body: io.NopCloser(strings.NewReader(body))}, nil
}

func TestDriveTicketDownloadAndRevocation(t *testing.T) {
	s := &downloadStore{artifact: Artifact{ID: "00000000-0000-0000-0000-000000000001", PermissionStatus: "approved", ArtifactInput: ArtifactInput{Kind: "game", Bytes: 4, URL: "https://drive.google.com/file/d/file_123456789/view", SHA256: strings.Repeat("a", 64), Format: "iso"}}}
	d := &fakeDrive{size: 4, checksum: s.artifact.SHA256}
	o := DownloadOptions{d, "https://api.example.org", strings.Repeat("s", 64)}
	h, err := newHandler(nil, s, Config{AdminToken: testToken, AdminSubject: "admin"}, o)
	if err != nil {
		t.Fatal(err)
	}
	send := func(method, path, token, byteRange string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, nil)
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		r.Header.Set("Range", byteRange)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	path := "/v1/admin/artifacts/" + s.artifact.ID + "/download-ticket"
	if w := send("POST", path, "", ""); w.Code != 401 || s.calls != 0 {
		t.Fatal("ticket minted anonymously")
	}
	w := send("POST", path, testToken, "")
	var ticket struct {
		URL string `json:"url"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &ticket) != nil {
		t.Fatal(w.Code, w.Body.String())
	}
	if strings.Contains(ticket.URL, testToken) {
		t.Fatal("admin token in URL")
	}
	w = send("GET", ticket.URL, "", "")
	if w.Code != 200 || w.Body.String() != "test" || w.Header().Get("Content-Length") != "4" {
		t.Fatal(w.Code, w.Body.String())
	}
	w = send("GET", ticket.URL, "", "bytes=1-2")
	if w.Code != 206 || w.Body.String() != "es" {
		t.Fatal(w.Code, w.Body.String())
	}
	w = send("HEAD", ticket.URL, "", "")
	if w.Code != 200 || w.Body.Len() != 0 || d.opened != 2 {
		t.Fatal("HEAD opened Drive media")
	}
	d.badRange = true
	if w = send("GET", ticket.URL, "", "bytes=1-2"); w.Code != 502 {
		t.Fatal("wrong upstream range accepted")
	}
	for _, raw := range []string{"bytes=-2", "bytes=4-5", "bytes=2-1", "bytes=0-1,2-3"} {
		if w = send("GET", ticket.URL, "", raw); w.Code != 416 {
			t.Fatal(raw, w.Code)
		}
	}
	before := s.calls
	if w = send("GET", ticket.URL+"tampered", "", ""); w.Code != 401 || s.calls != before {
		t.Fatal("tampered ticket reached store")
	}
	s.artifact.PermissionStatus = "denied"
	if w = send("GET", ticket.URL, "", ""); w.Code != 403 {
		t.Fatal("revoked artifact downloaded")
	}
	s.artifact.PermissionStatus = "approved"
	d.unavailable = true
	if w = send("GET", ticket.URL, "", ""); w.Code != 502 {
		t.Fatal("moved file downloaded")
	}
	d.unavailable = false
	d.size = 5
	if w = send("GET", ticket.URL, "", ""); w.Code != 409 {
		t.Fatal("changed size downloaded")
	}
	now := time.Now()
	for _, expiry := range []int64{now.Add(-time.Second).Unix(), now.Add(25 * time.Hour).Unix()} {
		raw := o.sign(downloadClaims{ID: s.artifact.ID, Expires: expiry})
		if _, ok := o.verify(raw, s.artifact.ID, now); ok {
			t.Fatal("invalid lifetime accepted")
		}
	}
	if _, ok := o.verify(o.sign(downloadClaims{ID: s.artifact.ID, Expires: now.Add(time.Hour).Unix()}), "another-artifact", now); ok {
		t.Fatal("ticket accepted for another artifact")
	}
}
