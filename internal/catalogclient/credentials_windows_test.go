//go:build windows

package catalogclient

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf16"
)

func TestSavedCredentialEncryptionPrecedenceAndTamper(t *testing.T) {
	root := t.TempDir()
	if _, err := loadSavedCredentials(root); !errors.Is(err, ErrCredentialsMissing) {
		t.Fatal(err)
	}
	token := strings.Repeat("k", 64)
	c, _ := NewCredentials("https://catalog.example.org", token)
	if err := saveCredentials(root, c); err != nil {
		t.Fatal(err)
	}
	path, _ := credentialPath(root)
	data, err := os.ReadFile(path)
	if err != nil || bytes.Contains(data, []byte(token)) || bytes.Contains(data, []byte(c.URL())) {
		t.Fatal("credential pair not encrypted")
	}
	loaded, err := loadSavedCredentials(root)
	if err != nil || loaded.token != token || loaded.URL() != c.URL() {
		t.Fatal("saved credential round trip failed", err)
	}
	// Replacement must work without deleting the working credential first.
	c.token = strings.Repeat("r", 64)
	if err = saveCredentials(root, c); err != nil {
		t.Fatal(err)
	}
	loaded, err = loadSavedCredentials(root)
	if err != nil || loaded.token != c.token {
		t.Fatal("credential replacement failed", err)
	}
	data[len(data)-1] ^= 1
	if err = os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = loadSavedCredentials(root); err == nil {
		t.Fatal("tampered credential accepted")
	}
}

func TestExistingAzureCredentialLoadsWithoutPowerShell(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "NCade", "CatalogApiAzure")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	token := strings.Repeat("legacy", 8)
	units := utf16.Encode([]rune(token))
	data := make([]byte, len(units)*2)
	for i, v := range units {
		binary.LittleEndian.PutUint16(data[i*2:], v)
	}
	encrypted, err := protectCredential(data, true)
	if err != nil {
		t.Fatal(err)
	}
	xml := fmt.Sprintf(`<Objs xmlns="http://schemas.microsoft.com/powershell/2004/04"><Obj><MS><SS N="AdminToken">%s</SS><SS N="DatabaseConnection">not-a-secret-to-decrypt</SS></MS></Obj></Objs>`, hex.EncodeToString(encrypted))
	if err = os.WriteFile(filepath.Join(dir, "secrets.clixml"), []byte(xml), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "drive.clixml"), []byte(`<Objs><Obj><MS><SS N="Credentials">not-a-secret-to-decrypt</SS><S N="PublicURL">https://azure.example.org</S></MS></Obj></Objs>`), 0600); err != nil {
		t.Fatal(err)
	}
	c, err := loadSavedCredentials(root)
	if err != nil || c.token != token || c.URL() != "https://azure.example.org" {
		t.Fatal("legacy Azure load failed", err)
	}
	operator, _ := NewCredentials("https://operator.example.org", strings.Repeat("o", 64))
	if err = saveCredentials(root, operator); err != nil {
		t.Fatal(err)
	}
	c, err = loadSavedCredentials(root)
	if err != nil || c.token != operator.token {
		t.Fatal("legacy administrator key overrode operator key", err)
	}
	path, _ := credentialPath(root)
	if err = os.WriteFile(path, []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = loadSavedCredentials(root); err == nil {
		t.Fatal("broken operator credential fell back to administrator")
	}
}
