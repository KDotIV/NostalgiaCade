package processenv

import "strings"

// Cabinet keeps the administrator's connection string out of child cores and
// third-party emulators when development and administration share a Windows user.
func Cabinet(environment []string) []string {
	result := make([]string, 0, len(environment))
	for _, entry := range environment {
		name, _, _ := strings.Cut(entry, "=")
		switch strings.ToUpper(name) {
		case "NCADE_POSTGRES_DSN", "NCADE_TEST_POSTGRES_DSN", "NCADE_ADMIN_TOKEN", "NCADE_ADMIN_SUBJECT", "NCADE_DRIVE_SERVICE_ACCOUNT_JSON", "NCADE_DOWNLOAD_SIGNING_KEY", "NCADE_CATALOG_API_TOKEN", "NCADE_OPERATOR_TOKEN", "AZURE_DEVOPS_EXT_PAT", "SYSTEM_ACCESSTOKEN":
			continue
		}
		result = append(result, entry)
	}
	return result
}
