package processenv

import (
	"strings"
	"testing"
)

func TestCabinetRemovesServerCredentials(t *testing.T) {
	names := []string{"NCADE_POSTGRES_DSN", "NCADE_TEST_POSTGRES_DSN", "NCADE_ADMIN_TOKEN", "NCADE_ADMIN_SUBJECT", "NCADE_DRIVE_SERVICE_ACCOUNT_JSON", "NCADE_DOWNLOAD_SIGNING_KEY", "NCADE_CATALOG_API_TOKEN", "NCADE_OPERATOR_TOKEN", "AZURE_DEVOPS_EXT_PAT", "SYSTEM_ACCESSTOKEN"}
	env := []string{"PATH=tools", "NCADE_DATA_DIR=cabinet"}
	for _, name := range names {
		env = append(env, strings.ToLower(name)+"=secret")
	}
	got := Cabinet(env)
	if strings.Join(got, ";") != "PATH=tools;NCADE_DATA_DIR=cabinet" {
		t.Fatal("server credential inherited by cabinet")
	}
}
