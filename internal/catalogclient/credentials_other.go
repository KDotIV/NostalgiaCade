//go:build !windows

package catalogclient

import "fmt"

func loadSavedCredentials(string) (Credentials, error) { return Credentials{}, ErrCredentialsMissing }
func saveCredentials(string, Credentials) error {
	return fmt.Errorf("encrypted credential storage is supported on Windows; supply NCADE_CATALOG_API_URL and NCADE_CATALOG_API_TOKEN through your secret manager on this platform")
}
