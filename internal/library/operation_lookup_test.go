package library

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestOperationByKeyReconcilesLostSubmitResponse(t *testing.T) {
	f := fixture(t)
	ctx := context.Background()
	const key = "checkpoint-before-submit"
	missing, err := f.m.OperationByKey(ctx, key)
	if err != nil || missing.Found || missing.Operation.ID != "" {
		t.Fatalf("unknown key did not return an empty lookup: %+v %v", missing, err)
	}
	for _, key := range []string{"", strings.Repeat("x", 129)} {
		if _, err := f.m.OperationByKey(ctx, key); err == nil || !strings.Contains(err.Error(), "invalid_request") {
			t.Fatalf("invalid lookup key accepted: %v", err)
		}
	}
	game := downloadable(entry(t, f, "download", "fixture game"))
	game.Source.URL = "https://approved.example/game.dol?ticket=synthetic-capability-do-not-return"
	started, release := make(chan struct{}), make(chan struct{})
	f.m.httpClient = &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
		close(started)
		select {
		case <-release:
		case <-r.Context().Done():
			return nil, r.Context().Err()
		}
		return &http.Response{StatusCode: http.StatusOK, ContentLength: game.Bytes, Body: io.NopCloser(strings.NewReader("fixture game"))}, nil
	})}
	op, err := f.m.Submit(ctx, Request{Key: key, Kind: "import", Import: &ImportRequest{Entry: game, GenreID: "racing"}})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("fixture download did not start")
	}
	// The caller can lose the submit response and recover its operation ID using
	// the prewritten checkpoint key, without replaying its signed URL request.
	found, err := f.m.OperationByKey(ctx, key)
	if err != nil || !found.Found || found.Operation.ID != op.ID || found.Operation.State != "running" {
		t.Fatalf("lost response was not reconciled: %+v %v", found, err)
	}
	statusJSON, err := json.Marshal(found)
	if err != nil || strings.Contains(string(statusJSON), "synthetic-capability") || strings.Contains(string(statusJSON), "request_json") || strings.Contains(string(statusJSON), game.Source.URL) {
		t.Fatalf("lookup exposed request data: %v", err)
	}
	close(release)
	if op = waitOperation(t, f.m, op); op.State != "completed" {
		t.Fatal(op)
	}
	f.m.Close()
	f.m, err = New(ctx, f.db, filepath.Join(f.base, "state"))
	if err != nil {
		t.Fatal(err)
	}
	found, err = f.m.OperationByKey(ctx, key)
	if err != nil || !found.Found || found.Operation.ID != op.ID || found.Operation.State != "completed" {
		t.Fatalf("completed checkpoint did not survive restart: %+v %v", found, err)
	}
	var count int
	if err = f.db.QueryRow("SELECT count(*) FROM operations WHERE idempotency_key=?", key).Scan(&count); err != nil || count != 1 {
		t.Fatalf("lookup duplicated an operation: %d %v", count, err)
	}
}
