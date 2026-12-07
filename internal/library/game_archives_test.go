package library

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const archiveFixtureBytes int64 = 102400
const archiveFixtureSHA = "059baba56abc08d91a8661c449cb778be7a5e86565659199f63d84c8e0d91963"

func archiveEntry(t *testing.T, f *testLibrary, name string, data []byte, installed int64) Entry {
	t.Helper()
	p := filepath.Join(f.base, name)
	if err := os.WriteFile(p, data, 0600); err != nil {
		t.Fatal(err)
	}
	return Entry{ID: "archived-game", Title: "Archive fixture", EmulatorID: "dolphin", Filename: name, Bytes: int64(len(data)), InstalledBytes: installed, SHA256: fmt.Sprintf("%x", sha256.Sum256(data)), Source: Source{Kind: "local", Path: p}}
}

func archiveFixture(t *testing.T, ext string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/archives/game" + ext)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

type tarMember struct {
	name, body string
	kind       byte
}

func tarFixture(t *testing.T, members ...tarMember) []byte {
	t.Helper()
	var b bytes.Buffer
	gz := gzip.NewWriter(&b)
	tw := tar.NewWriter(gz)
	for _, member := range members {
		h := &tar.Header{Name: member.name, Mode: 0600, Typeflag: member.kind, Size: int64(len(member.body))}
		if member.kind == tar.TypeSymlink || member.kind == tar.TypeLink {
			h.Linkname = "../outside.iso"
		}
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(member.body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func zipFixture(t *testing.T, members ...tarMember) []byte {
	t.Helper()
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for _, member := range members {
		h := &zip.FileHeader{Name: member.name, Method: zip.Deflate}
		h.SetMode(0600)
		switch member.kind {
		case tar.TypeDir:
			h.SetMode(os.ModeDir | 0700)
		case tar.TypeSymlink:
			h.SetMode(os.ModeSymlink | 0600)
		}
		file, err := w.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(file, member.body); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func assertNoArchiveTemps(t *testing.T, f *testLibrary) {
	t.Helper()
	files, err := os.ReadDir(filepath.Join(f.setup.Paths.ROMs, "content"))
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		if strings.HasPrefix(file.Name(), ".") {
			t.Fatalf("temporary file remains: %s", file.Name())
		}
	}
}

func TestGameArchiveInstallAndSuiteRetention(t *testing.T) {
	body := strings.Repeat("Synthetic NCade archive fixture. Not a real game.\n", 2048)
	for _, ext := range []string{".zip", ".ZIP", ".7z", ".rar", ".tar.gz", ".tgz", ".tagz"} {
		t.Run(ext, func(t *testing.T) {
			f := fixture(t)
			var data []byte
			if ext == ".7z" || ext == ".rar" {
				data = archiveFixture(t, ext)
			} else if strings.EqualFold(ext, ".zip") {
				data = zipFixture(t, tarMember{"folder/", "", tar.TypeDir}, tarMember{"folder/game.iso", body, tar.TypeReg}, tarMember{"README.txt", "Test data", tar.TypeReg})
			} else {
				data = tarFixture(t, tarMember{"folder/game.iso", body, tar.TypeReg}, tarMember{"README.txt", "Test data", tar.TypeReg})
			}
			e := archiveEntry(t, f, "game"+ext, data, archiveFixtureBytes)
			manifest := Manifest{Version: 1, ID: "archive", GenreID: "racing", Games: []Entry{e}}
			plan, err := f.m.Plan(context.Background(), manifest)
			if err != nil || plan.AcquireBytes != e.Bytes || plan.RequiredBytes != e.Bytes+e.InstalledBytes {
				t.Fatal(plan, err)
			}
			// Admin submissions need only the download size; inspect on installation.
			e.InstalledBytes = 0
			manifest.Games = []Entry{e}
			plan, err = f.m.Plan(context.Background(), manifest)
			if err != nil || plan.UnmeasuredArchives != 1 || plan.RequiredBytes != e.Bytes {
				t.Fatal(plan, err)
			}
			switchTo(t, f, "racing", e)
			games, err := f.m.Games(context.Background())
			if err != nil || len(games) != 1 {
				t.Fatal(games, err)
			}
			g := games[0]
			if filepath.Ext(g.Path) != ".iso" || g.SHA256 != archiveFixtureSHA || g.Bytes != archiveFixtureBytes || g.ArtifactID != artifactName(e) {
				t.Fatal(g)
			}
			if err := verifyFile(context.Background(), g.Path, g.SHA256, g.Bytes); err != nil {
				t.Fatal(err)
			}
			assertNoArchiveTemps(t, f)
			if _, err := os.Stat(e.Source.Path); err != nil {
				t.Fatal("original removed", err)
			}
			// Retain the verified image even when the original removable media is gone.
			if err := os.Remove(e.Source.Path); err != nil {
				t.Fatal(err)
			}
			plan, err = f.m.Plan(context.Background(), manifest)
			if err != nil || plan.AcquireBytes != 0 || plan.RequiredBytes != 0 {
				t.Fatal(plan, err)
			}
			switchTo(t, f, "fighting", e)
			switchTo(t, f, "racing", entry(t, f, "replacement", "new game"))
			if _, err := os.Stat(g.Path); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("old extracted image not reclaimed", err)
			}
		})
	}
}

func TestGameArchiveRejectsUnsafeOrAmbiguousContent(t *testing.T) {
	tests := []struct {
		name    string
		members []tarMember
		size    int64
		code    string
	}{
		{"traversal", []tarMember{{"../game.iso", "game", tar.TypeReg}}, 4, "unsafe_archive"},
		{"absolute", []tarMember{{"/game.iso", "game", tar.TypeReg}}, 4, "unsafe_archive"},
		{"windows", []tarMember{{"CON.iso", "game", tar.TypeReg}}, 4, "unsafe_archive"},
		{"symlink", []tarMember{{"game.iso", "", tar.TypeSymlink}}, 4, "unsafe_archive"},
		{"hardlink", []tarMember{{"game.iso", "", tar.TypeLink}}, 4, "unsafe_archive"},
		{"two-images", []tarMember{{"one.iso", "game", tar.TypeReg}, {"two.iso", "game", tar.TypeReg}}, 4, "ambiguous_archive"},
		{"case-collision", []tarMember{{"game.iso", "game", tar.TypeReg}, {"GAME.ISO", "game", tar.TypeReg}}, 4, "unsafe_archive"},
		{"wrong-emulator", []tarMember{{"game.nsp", "game", tar.TypeReg}}, 4, "unsupported_format"},
		{"wrong-size", []tarMember{{"game.iso", "game", tar.TypeReg}}, 5, "size_mismatch"},
	}
	for _, ext := range []string{".tgz", ".zip"} {
		for _, tc := range tests {
			if ext == ".zip" && tc.name == "hardlink" {
				continue // ZIP has no tar-style hard-link entry.
			}
			t.Run(tc.name+ext, func(t *testing.T) {
				f := fixture(t)
				data := tarFixture(t, tc.members...)
				if ext == ".zip" {
					data = zipFixture(t, tc.members...)
				}
				e := archiveEntry(t, f, "game"+ext, data, tc.size)
				op := submit(t, f, Request{Kind: "import", Import: &ImportRequest{Entry: e, GenreID: "racing"}})
				if op.State != "failed" || !strings.Contains(op.Error, tc.code) {
					t.Fatal(op)
				}
				games, err := f.m.Games(context.Background())
				if err != nil || len(games) != 0 {
					t.Fatal(games, err)
				}
				assertNoArchiveTemps(t, f)
			})
		}
	}
}

func TestGameZipRejectsInvalidMembers(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func([]byte, int)
		code   string
	}{
		{"encrypted", func(b []byte, central int) { b[central+8] |= 1 }, "unsafe_archive"},
		{"crc", func(b []byte, central int) { b[central+16] ^= 1 }, "checksum"},
		{"oversized-extras", func(b []byte, central int) {
			copy(b[central+46:], "game.txt")
			binary.LittleEndian.PutUint32(b[central+24:], uint32(maxArchiveExtras+1))
		}, "invalid_archive"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := fixture(t)
			data := zipFixture(t, tarMember{"game.iso", "game", tar.TypeReg})
			central := bytes.LastIndex(data, []byte{'P', 'K', 1, 2})
			if central < 0 {
				t.Fatal("missing ZIP central directory")
			}
			tc.change(data, central)
			// The outer hash is valid; reject invalid content inside the ZIP.
			e := archiveEntry(t, f, "game.zip", data, 0)
			op := submit(t, f, Request{Kind: "import", Import: &ImportRequest{Entry: e, GenreID: "racing"}})
			if op.State != "failed" || !strings.Contains(op.Error, tc.code) {
				t.Fatal(op)
			}
			assertNoArchiveTemps(t, f)
		})
	}
	t.Run("zip64-size-limit", func(t *testing.T) {
		f := fixture(t)
		var b bytes.Buffer
		w := zip.NewWriter(&b)
		if _, err := w.CreateRaw(&zip.FileHeader{Name: "game.iso", Method: zip.Store, UncompressedSize64: uint64(maxGameBytes) + 1}); err != nil {
			t.Fatal(err)
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		e := archiveEntry(t, f, "game.zip", b.Bytes(), 0)
		op := submit(t, f, Request{Kind: "import", Import: &ImportRequest{Entry: e, GenreID: "racing"}})
		if op.State != "failed" || !strings.Contains(op.Error, "invalid_archive") {
			t.Fatal(op)
		}
		assertNoArchiveTemps(t, f)
	})
}

func TestGameArchiveDownloadIntegrityAndRetry(t *testing.T) {
	for _, ext := range []string{".7z", ".zip"} {
		t.Run(ext, func(t *testing.T) {
			f := fixture(t)
			var valid []byte
			if ext == ".zip" {
				valid = zipFixture(t, tarMember{"game.iso", strings.Repeat("Synthetic NCade archive fixture. Not a real game.\n", 2048), tar.TypeReg})
			} else {
				valid = archiveFixture(t, ext)
			}
			e := downloadable(archiveEntry(t, f, "game"+ext, valid, archiveFixtureBytes))
			payload := bytes.Repeat([]byte("x"), len(valid))
			f.m.httpClient = &http.Client{Transport: transportFunc(func(*http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: 200, ContentLength: int64(len(payload)), Body: io.NopCloser(bytes.NewReader(payload)), Header: make(http.Header)}, nil
			})}
			op := submit(t, f, Request{Kind: "import", Import: &ImportRequest{Entry: e, GenreID: "racing"}})
			if op.State != "failed" || !strings.Contains(op.Error, "hash_mismatch") {
				t.Fatal(op)
			}
			assertNoArchiveTemps(t, f)
			payload = valid
			op, err := f.m.Retry(context.Background(), op.ID)
			if err != nil {
				t.Fatal(err)
			}
			if op = waitOperation(t, f.m, op); op.State != "completed" {
				t.Fatal(op)
			}
			assertNoArchiveTemps(t, f)
			// Persistent imports are retained when a different managed suite is installed.
			games, err := f.m.Games(context.Background())
			if err != nil || len(games) != 1 || games[0].Scope != "local" {
				t.Fatal(games, err)
			}
			switchTo(t, f, "fighting", entry(t, f, "replacement", "different game"))
			if err := verifyFile(context.Background(), games[0].Path, archiveFixtureSHA, archiveFixtureBytes); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestGameZipCancellation(t *testing.T) {
	f := fixture(t)
	e := archiveEntry(t, f, "game.zip", zipFixture(t, tarMember{"game.iso", "game", tar.TypeReg}), 4)
	file, err := os.Open(e.Source.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = f.m.extractGameArchive(ctx, file, ".zip", "dolphin", 4, io.Discard, f.setup.Paths.ROMs)
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestGameArchiveDiskAndSourcePreflight(t *testing.T) {
	f := fixture(t)
	e := archiveEntry(t, f, "game.7z", archiveFixture(t, ".7z"), archiveFixtureBytes)
	if err := f.m.validateEntry(context.Background(), f.setup, e, true); err == nil {
		t.Fatal("archive reference accepted")
	}
	missing := e
	missing.InstalledBytes = 0
	if err := f.m.validateEntry(context.Background(), f.setup, missing); err != nil {
		t.Fatal("archive should measure its image during extraction", err)
	}
	f.m.freeBytes = func(string) (int64, error) { return e.Bytes + e.InstalledBytes + f.m.reserveBytes - 1, nil }
	if _, err := f.m.Plan(context.Background(), Manifest{Version: 1, ID: "archive", GenreID: "racing", Games: []Entry{e}}); err == nil {
		t.Fatal("archive temporary space not included")
	}
}

func TestGameArchiveCancellationAndCorruptTrailer(t *testing.T) {
	f := fixture(t)
	data := tarFixture(t, tarMember{"game.iso", "game", tar.TypeReg})
	e := archiveEntry(t, f, "game.tgz", data, 4)
	file, err := os.Open(e.Source.Path)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = f.m.extractGameArchive(ctx, file, ".tar.gz", "dolphin", 4, io.Discard, f.setup.Paths.ROMs)
	file.Close()
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	// The outer SHA can be valid even if the supplied archive itself is corrupt.
	data[len(data)-8] ^= 1
	e = archiveEntry(t, f, "game.tgz", data, 4)
	op := submit(t, f, Request{Kind: "import", Import: &ImportRequest{Entry: e, GenreID: "racing"}})
	if op.State != "failed" {
		t.Fatal("corrupt gzip checksum accepted", op)
	}
	assertNoArchiveTemps(t, f)
}

func TestGameArchiveRejectsConcatenatedTarFiles(t *testing.T) {
	f := fixture(t)
	first := tarFixture(t, tarMember{"one.iso", "game", tar.TypeReg})
	second := tarFixture(t, tarMember{"two.iso", "game", tar.TypeReg})
	e := archiveEntry(t, f, "joined.tgz", append(first, second...), 4)
	op := submit(t, f, Request{Kind: "import", Import: &ImportRequest{Entry: e, GenreID: "racing"}})
	if op.State != "failed" || !strings.Contains(op.Error, "invalid_archive") {
		t.Fatal(op)
	}
	assertNoArchiveTemps(t, f)
}

func TestGameArchiveInterruptedExtractionRecovery(t *testing.T) {
	f := fixture(t)
	e := archiveEntry(t, f, "game.rar", archiveFixture(t, ".rar"), archiveFixtureBytes)
	r := Request{Key: "interrupted-archive", Kind: "import", Import: &ImportRequest{Entry: e, GenreID: "racing"}}
	body, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	id := newID()
	if _, err := f.db.Exec("INSERT INTO operations(id,idempotency_key,kind,state,phase,request_json) VALUES(?,?,'import','running','extracting_archive',?)", id, r.Key, string(body)); err != nil {
		t.Fatal(err)
	}
	content := filepath.Join(f.setup.Paths.ROMs, "content")
	if err := os.MkdirAll(content, 0700); err != nil {
		t.Fatal(err)
	}
	for _, prefix := range []string{".archive-", ".extract-", ".partial-"} {
		write(t, filepath.Join(content, prefix+id), "incomplete")
	}
	f.m.Close()
	f.m, err = New(context.Background(), f.db, filepath.Join(f.base, "state"))
	if err != nil {
		t.Fatal(err)
	}
	assertNoArchiveTemps(t, f)
	op, err := f.m.Retry(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if op = waitOperation(t, f.m, op); op.State != "completed" {
		t.Fatal(op)
	}
	assertNoArchiveTemps(t, f)
}
