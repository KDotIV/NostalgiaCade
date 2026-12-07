package apihost

import (
	"io"
	"testing"
)

func TestLocalSnapshotConfigurationBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name string
		vars map[string]string
		bad  bool
	}{
		{name: "local"},
		{name: "invalid switch", vars: map[string]string{"NCADE_API_LOCAL_SNAPSHOT": "maybe"}, bad: true},
		{name: "remote database", vars: map[string]string{"NCADE_POSTGRES_DSN": "postgres://test@example.org/ncade_snapshot?sslmode=verify-full"}, bad: true},
		{name: "remote fallback", vars: map[string]string{"NCADE_POSTGRES_DSN": "host=127.0.0.1,qa.example.org user=test dbname=ncade_snapshot sslmode=disable"}, bad: true},
		{name: "other local database", vars: map[string]string{"NCADE_POSTGRES_DSN": "postgres://test@127.0.0.1/qa?sslmode=disable"}, bad: true},
		{name: "public listener", vars: map[string]string{"NCADE_API_LISTEN": "0.0.0.0:8080", "NCADE_API_BEHIND_TLS_PROXY": "true"}, bad: true},
		{name: "proxy", vars: map[string]string{"NCADE_API_BEHIND_TLS_PROXY": "true"}, bad: true},
		{name: "drive credentials", vars: map[string]string{"NCADE_DRIVE_SERVICE_ACCOUNT_JSON": "synthetic"}, bad: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := testEnv()
			env["NCADE_API_LOCAL_SNAPSHOT"] = "true"
			env["NCADE_POSTGRES_DSN"] = "postgres://test@127.0.0.1/ncade_snapshot?sslmode=disable"
			for k, v := range tc.vars {
				env[k] = v
			}
			config, err := Load(nil, func(k string) string { return env[k] }, io.Discard)
			if (err != nil) != tc.bad {
				t.Fatalf("error = %v, want error %v", err, tc.bad)
			}
			if err == nil && !config.Admin.ReadOnlySnapshot {
				t.Fatal("snapshot restrictions were not enabled")
			}
		})
	}
}
