package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/KdotIV/NostalgiaCade/internal/catalogclient"
	"github.com/KdotIV/NostalgiaCade/internal/emucatalog"
)

func TestCatalogEnrollmentAndNormalLaunchUseSavedCredentials(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows encrypted credential storage")
	}
	t.Setenv("LOCALAPPDATA", t.TempDir())
	t.Setenv("NCADE_CATALOG_API_URL", "")
	t.Setenv("NCADE_CATALOG_API_TOKEN", "")
	key := strings.Repeat("test-key", 8)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+key {
			http.Error(w, "unauthorized", 401)
			return
		}
		if r.URL.Path == "/v1/catalog/emulators" {
			_ = json.NewEncoder(w).Encode(emucatalog.Builtin())
			return
		}
		if r.URL.Path == "/v1/catalog/genres" {
			fmt.Fprint(w, "[]")
			return
		}
		http.NotFound(w, r)
	}))
	defer server.Close()
	var output bytes.Buffer
	args := []string{"emulator", "catalog"}
	if err := Run(context.Background(), args, strings.NewReader(server.URL+"\n"+key+"\n"), &output); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output.String(), "One-time catalog") || strings.Contains(output.String(), key) {
		t.Fatal("enrollment missing or secret echoed")
	}
	output.Reset()
	if err := Run(context.Background(), args, strings.NewReader(""), &output); err != nil {
		t.Fatal("normal launch required input", err)
	}
	if strings.Contains(output.String(), "Operator API key") || !strings.Contains(output.String(), "dolphin") {
		t.Fatal("normal launch did not reuse saved connection")
	}
	output.Reset()
	// Exercise the nested administrator reader, too. A bad key must not replace
	// the working connection, and no secret may appear in terminal output.
	bad := strings.Repeat("wrong", 8)
	if err := Run(context.Background(), []string{"admin"}, strings.NewReader("api configure --url "+server.URL+"\n"+bad+"\napi status\nexit\n"), &output); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(output.String(), bad) || !strings.Contains(output.String(), "returned 401") || !strings.Contains(output.String(), "Catalog access verified") {
		t.Fatal("failed enrollment changed saved access or exposed input")
	}
	c, err := catalogclient.LoadCredentials(os.Getenv)
	if err != nil || c.Check(context.Background()) != nil {
		t.Fatal("saved connection lost", err)
	}
}

func TestAdminCommandParsingAndExit(t *testing.T) {
	args, err := commandWords(`genre switch --manifest "C:\NCade Suites\racing.json"`)
	if err != nil || !reflect.DeepEqual(args, []string{"genre", "switch", "--manifest", `C:\NCade Suites\racing.json`}) {
		t.Fatal(args, err)
	}
	if _, err = commandWords(`import --path "unfinished`); err == nil {
		t.Fatal("unclosed quote accepted")
	}
	var out bytes.Buffer
	if err = Run(context.Background(), []string{"--data-dir", t.TempDir(), "admin"}, strings.NewReader("help\nexit\n"), &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "onboard") || !strings.Contains(out.String(), "Ctrl+Shift+F10") {
		t.Fatal(out.String())
	}
}

func scriptedPrompt(t *testing.T, answers []string, out *bytes.Buffer) func(string) (string, error) {
	t.Helper()
	i := 0
	return func(label string) (string, error) {
		fmt.Fprintln(out, label)
		if i >= len(answers) {
			return "", fmt.Errorf("unexpected extra prompt: %s", label)
		}
		answer := answers[i]
		i++
		return answer, nil
	}
}

func TestSetupGuideRepairsOverlapBeforeConfirmation(t *testing.T) {
	base := t.TempDir()
	repeated := filepath.Join(base, "same")
	root := filepath.Join(base, ".ncade")
	answers := []string{"2", repeated, repeated, repeated, repeated, repeated, repeated, "1", root, "", "yes"}
	var output bytes.Buffer
	setup, err := setupGuide(filepath.Join(base, "state"), scriptedPrompt(t, answers, &output), &output)
	if err != nil {
		t.Fatal(err)
	}
	if setup.Root != root || setup.Paths.ROMs != filepath.Join(root, "ROMs") {
		t.Fatal(setup)
	}
	text := output.String()
	conflict, confirmation := strings.Index(text, "overlapping_paths"), strings.Index(text, "Create/use these folders?")
	if conflict < 0 || confirmation < conflict || strings.Count(text, "Create/use these folders?") != 1 {
		t.Fatal("confirmation preceded validation", text)
	}
	for _, path := range []string{root, repeated} {
		if _, err = os.Stat(path); !os.IsNotExist(err) {
			t.Fatal("guide created files before core configuration")
		}
	}
}

func TestSetupGuideSupportsIndividualPathsAndCancellation(t *testing.T) {
	base := t.TempDir()
	answers := []string{"2"}
	for _, name := range []string{"Emulators", "ROMs", "Firmware", "Saves", "Settings", "Cache"} {
		answers = append(answers, filepath.Join(base, name))
	}
	answers = append(answers, "downloads.example.org", "yes")
	var output bytes.Buffer
	setup, err := setupGuide(filepath.Join(base, "state"), scriptedPrompt(t, answers, &output), &output)
	if err != nil || setup.Root != "" || setup.Paths.Saves != filepath.Join(base, "Saves") {
		t.Fatalf("%+v %v", setup, err)
	}
	output.Reset()
	if _, err = setupGuide(base, scriptedPrompt(t, []string{"q"}, &output), &output); err == nil || !strings.Contains(err.Error(), "canceled") {
		t.Fatalf("cancel: %v", err)
	}
}
