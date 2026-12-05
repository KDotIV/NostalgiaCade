//go:build windows

package catalogclient

import (
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

const credentialLimit = 256 * 1024

func credentialPath(root string) (string, error) {
	if root == "" || !filepath.IsAbs(root) {
		return "", fmt.Errorf("Windows local application data directory is unavailable")
	}
	return filepath.Join(root, "NCade", "Operator", "catalog.credential"), nil
}

// DPAPI encrypts the complete URL/key pair for the current Windows user on this
// machine. No plaintext credential files or machine-wide decryption are used.
func protectCredential(data []byte, encrypt bool) ([]byte, error) {
	if len(data) == 0 || len(data) > credentialLimit {
		return nil, fmt.Errorf("invalid encrypted credential")
	}
	in := windows.DataBlob{Size: uint32(len(data)), Data: &data[0]}
	var out windows.DataBlob
	var err error
	if encrypt {
		err = windows.CryptProtectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	} else {
		err = windows.CryptUnprotectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	}
	if err != nil {
		return nil, fmt.Errorf("Windows could not unlock/save the catalog credential for this user; run ncade api configure")
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	buffer := unsafe.Slice(out.Data, out.Size)
	defer clear(buffer)
	return append([]byte(nil), buffer...), nil
}

func saveCredentials(root string, c Credentials) error {
	if _, err := NewCredentials(c.origin, c.token); err != nil {
		return err
	}
	path, err := credentialPath(root)
	if err != nil {
		return err
	}
	data, err := json.Marshal(struct {
		URL   string `json:"url"`
		Token string `json:"token"`
	}{c.origin, c.token})
	if err != nil {
		return fmt.Errorf("could not encode catalog credential")
	}
	defer clear(data)
	encrypted, err := protectCredential(data, true)
	if err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return fmt.Errorf("could not create operator credential directory")
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".credential-*")
	if err != nil {
		return fmt.Errorf("could not create encrypted credential file")
	}
	defer os.Remove(f.Name())
	_, writeErr := f.Write(encrypted)
	if writeErr == nil {
		writeErr = f.Sync()
	}
	closeErr := f.Close()
	if writeErr != nil || closeErr != nil {
		return fmt.Errorf("could not save encrypted catalog credential")
	}
	if err = os.Rename(f.Name(), path); err != nil {
		return fmt.Errorf("could not replace encrypted catalog credential")
	}
	return nil
}

func readCredentialFile(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, credentialLimit+1))
	if err != nil || len(data) > credentialLimit {
		return nil, fmt.Errorf("invalid saved catalog credential")
	}
	return data, nil
}

func loadSavedCredentials(root string) (Credentials, error) {
	path, err := credentialPath(root)
	if err != nil {
		return Credentials{}, err
	}
	encrypted, err := readCredentialFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return loadLegacyAzureCredential(root)
	}
	if err != nil {
		return Credentials{}, fmt.Errorf("could not read saved catalog credential; run ncade api configure")
	}
	data, err := protectCredential(encrypted, false)
	if err != nil {
		return Credentials{}, err
	}
	defer clear(data)
	var saved struct {
		URL   string `json:"url"`
		Token string `json:"token"`
	}
	if json.Unmarshal(data, &saved) != nil {
		return Credentials{}, fmt.Errorf("invalid saved catalog credential; run ncade api configure")
	}
	c, err := NewCredentials(saved.URL, saved.Token)
	c.source = "encrypted Windows credential"
	return c, err
}

// Compatibility with the Azure helper's existing Export-Clixml files. Only the
// public API origin and AdminToken are selected; Drive/DB secrets are not read.
func loadLegacyAzureCredential(root string) (Credentials, error) {
	directory := filepath.Join(root, "NCade", "CatalogApiAzure")
	value, err := legacyProperty(filepath.Join(directory, "secrets.clixml"), "SS", "AdminToken")
	if errors.Is(err, os.ErrNotExist) {
		return Credentials{}, ErrCredentialsMissing
	}
	if err != nil {
		return Credentials{}, fmt.Errorf("could not read saved Azure credential; run ncade api configure")
	}
	baseURL, err := legacyProperty(filepath.Join(directory, "drive.clixml"), "S", "PublicURL")
	if err != nil {
		return Credentials{}, fmt.Errorf("saved Azure API URL unavailable; run ncade api configure")
	}
	encrypted, err := hex.DecodeString(value)
	if err != nil {
		return Credentials{}, fmt.Errorf("invalid saved Azure credential")
	}
	data, err := protectCredential(encrypted, false)
	if err != nil {
		return Credentials{}, err
	}
	defer clear(data)
	if len(data)%2 != 0 {
		return Credentials{}, fmt.Errorf("invalid saved Azure credential")
	}
	units := make([]uint16, len(data)/2)
	defer clear(units)
	for i := range units {
		units[i] = binary.LittleEndian.Uint16(data[2*i:])
	}
	c, err := NewCredentials(baseURL, string(utf16.Decode(units)))
	c.source = "saved Azure administrator credential"
	return c, err
}

func legacyProperty(path, kind, name string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	d := xml.NewDecoder(io.LimitReader(f, credentialLimit))
	for {
		token, err := d.Token()
		if err != nil {
			return "", fmt.Errorf("saved Azure credential field unavailable")
		}
		start, ok := token.(xml.StartElement)
		if !ok || start.Name.Local != kind {
			continue
		}
		for _, attr := range start.Attr {
			if attr.Name.Local == "N" && attr.Value == name {
				var value string
				err = d.DecodeElement(&value, &start)
				return value, err
			}
		}
	}
}
