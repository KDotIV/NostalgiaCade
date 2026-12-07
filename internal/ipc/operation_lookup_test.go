package ipc

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KdotIV/NostalgiaCade/internal/core"
	"github.com/KdotIV/NostalgiaCade/internal/database"
	"github.com/KdotIV/NostalgiaCade/internal/library"
)

func TestOperationLookupRPCDoesNotExposePersistedRequest(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	db, err := database.OpenSQLite(ctx, filepath.Join(dir, "cabinet.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = database.Migrate(ctx, db, "sqlite"); err != nil {
		t.Fatal(err)
	}
	manager, err := library.New(ctx, db, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	const secretRequest = `{"source":{"url":"https://approved.example/game?ticket=private-capability"}}`
	if _, err = db.Exec("INSERT INTO operations(id,idempotency_key,kind,state,request_json) VALUES('operation-id','stable-key','switch','completed',?)", secretRequest); err != nil {
		t.Fatal(err)
	}
	server := &Server{Service: &core.Service{DB: db, Library: manager}}
	for _, tc := range []struct {
		name, params string
		found        bool
		wantCode     int
	}{
		{"found", `{"key":"stable-key"}`, true, 0},
		{"not submitted", `{"key":"unknown-key"}`, false, 0},
		{"missing key", `{}`, false, -32010},
		{"invalid parameter", `{"key":"stable-key","request":true}`, false, -32602},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result, rpcErr, shutdown := server.libraryCall(ctx, Request{Method: "operations.byKey", Params: json.RawMessage(tc.params)})
			if shutdown {
				t.Fatal("lookup requested shutdown")
			}
			if tc.wantCode != 0 {
				if rpcErr == nil || rpcErr.Code != tc.wantCode {
					t.Fatalf("wrong RPC rejection: %+v", rpcErr)
				}
				return
			}
			if rpcErr != nil {
				t.Fatal(rpcErr)
			}
			body, err := json.Marshal(result)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(body), "private-capability") || strings.Contains(string(body), "request") {
				t.Fatal("lookup RPC exposed the persisted request")
			}
			var lookup library.OperationLookup
			if err = json.Unmarshal(body, &lookup); err != nil || lookup.Found != tc.found {
				t.Fatalf("wrong lookup response: %+v %v", lookup, err)
			}
			if tc.found && (lookup.Operation.ID != "operation-id" || lookup.Operation.State != "completed") {
				t.Fatalf("wrong operation status: %+v", lookup.Operation)
			}
		})
	}
	// Verification must be wired to the core's strict request validator, never
	// fall through to an unknown method or accept additional IPC parameters.
	for _, tc := range []struct {
		params string
		code   int
	}{{`{}`, -32010}, {`{"manifest":{},"operationId":"operation-id","extra":true}`, -32602}} {
		_, rpcErr, shutdown := server.libraryCall(ctx, Request{Method: "library.verify", Params: json.RawMessage(tc.params)})
		if shutdown || rpcErr == nil || rpcErr.Code != tc.code {
			t.Fatalf("wrong verification RPC rejection: %+v", rpcErr)
		}
	}
}
