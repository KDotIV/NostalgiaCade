//go:build ncade_desktop

package database

import (
	"io/fs"
	"strings"
	"testing"
)

func TestDesktopMigrationScope(t *testing.T) {
	if err := fs.WalkDir(migrations, ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.IsDir() && !strings.HasPrefix(path, "migrations/sqlite/") {
			t.Errorf("desktop embeds an asset outside SQLite: %s", path)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := fs.Stat(migrations, "migrations/sqlite/README.md"); err != nil {
		t.Fatal("SQLite assets are not embedded:", err)
	}
}
