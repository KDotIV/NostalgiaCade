package library

import (
	"archive/zip"
	"context"
	"encoding/hex"
	"encoding/json"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/KdotIV/NostalgiaCade/internal/emucatalog"
)

type FirmwareRequest struct {
	ID         string            `json:"id"`
	Kind       string            `json:"kind"`
	Path       string            `json:"path"`
	ArtifactID string            `json:"artifactId,omitempty"`
	Download   *FirmwareDownload `json:"download,omitempty"`
}
type FirmwareDownload struct {
	URL    string `json:"url"`
	SHA256 string `json:"sha256"`
	Bytes  int64  `json:"bytes"`
	Format string `json:"format"`
}
type firmwareFile struct {
	source, target, hash string
	size                 int64
}

// Firmware comes from operator-selected local files or the private catalog.
// Validation checks integrity and structure, not emulator compatibility.
func (m *Manager) runFirmwareImport(ctx context.Context, op string, r FirmwareRequest) error {
	p, err := m.profile(ctx, r.ID)
	if err != nil {
		return err
	}
	if p.prepared != p.hash {
		return fail("profile_not_prepared", "prepare this emulator profile first")
	}
	if err = p.validateRouting(); err != nil {
		return err
	}
	source := r.Path
	if r.Download != nil {
		if r.Path != "" {
			return fail("invalid_source", "choose a local path or catalog firmware, not both")
		}
		var cleanup func()
		source, cleanup, err = m.acquireFirmware(ctx, op, r)
		if err != nil {
			return err
		}
		defer cleanup()
	}
	source, err = cleanPath(source)
	if err != nil {
		return err
	}
	if err = m.phase(ctx, op, "validating_firmware"); err != nil {
		return err
	}
	destination := ""
	directory := false
	fw := filepath.Join(p.paths.Firmware, p.e.ID)
	switch {
	case r.Kind == "bios" && (p.e.Adapter == "duckstation" || p.e.Adapter == "pcsx2"):
		st, err := os.Stat(source)
		if err != nil {
			return err
		}
		valid := st.Size() == 512*1024 || st.Size() == 1024*1024
		if p.e.Adapter == "pcsx2" {
			valid = st.Size() == 4*1024*1024
		}
		if !st.Mode().IsRegular() || !valid {
			return fail("invalid_firmware", "BIOS size does not match the selected system")
		}
		destination = filepath.Join(fw, "bios", "bios.bin")
	case r.Kind == "switch-keys" && p.e.Adapter == "eden":
		st, err := os.Stat(source)
		if err != nil {
			return err
		}
		if !st.Mode().IsRegular() || st.Size() > 1024*1024 {
			return fail("invalid_firmware", "select a prod.keys text file smaller than 1 MiB")
		}
		b, err := os.ReadFile(source)
		if err != nil {
			return err
		}
		if !validSwitchKeys(b) {
			return fail("invalid_firmware", "prod.keys has no recognized key entries")
		}
		destination = filepath.Join(fw, "keys", "prod.keys")
	case r.Kind == "ps3-flash" && p.e.Adapter == "rpcs3":
		if st, err := os.Stat(filepath.Join(source, "vsh", "module", "vsh.self")); err != nil || !st.Mode().IsRegular() || st.Size() < 1 {
			return fail("invalid_firmware", "select the dev_flash directory containing vsh/module/vsh.self")
		}
		destination = filepath.Join(fw, "dev_flash")
		directory = true
	case r.Kind == "ps3-pup" && p.e.Adapter == "rpcs3":
		file, err := os.Open(source)
		if err != nil {
			return err
		}
		st, statErr := file.Stat()
		header := make([]byte, 8)
		_, readErr := io.ReadFull(file, header)
		file.Close()
		if statErr != nil || !st.Mode().IsRegular() || st.Size() < 1024 || st.Size() > 1024*1024*1024 || readErr != nil || string(header) != "SCEUF\x00\x00\x00" {
			return fail("invalid_firmware", "select a PS3 update PUP file with a valid header (maximum 1 GiB)")
		}
		destination = filepath.Join(fw, "PS3UPDAT.PUP")
	case r.Kind == "switch-firmware" && p.e.Adapter == "eden":
		destination = filepath.Join(fw, "nand", "system", "Contents", "registered")
		directory = true
	default:
		return fail("invalid_firmware", "firmware kind is not supported by this adapter")
	}
	if contained(source, destination) || contained(destination, source) {
		return fail("invalid_source", "firmware source and destination must be separate")
	}
	var files []firmwareFile
	var total int64
	add := func(src, dst string) error {
		if len(files) >= 20000 {
			return fail("invalid_firmware", "too many firmware files")
		}
		if err := noLinks(src); err != nil {
			return err
		}
		st, err := os.Stat(src)
		if err != nil {
			return err
		}
		if !st.Mode().IsRegular() || (st.Size() < 1 && r.Kind != "ps3-flash") || st.Size() > 2*1024*1024*1024 {
			return fail("invalid_firmware", "firmware must contain regular files no larger than 2 GiB; empty files are allowed only in PS3 flash trees")
		}
		total += st.Size()
		if total > 8*1024*1024*1024 {
			return fail("invalid_firmware", "firmware exceeds 8 GiB")
		}
		f, err := os.Open(src)
		if err != nil {
			return err
		}
		hash, n, err := hashStream(ctx, f, nil, st.Size(), nil)
		f.Close()
		if err != nil {
			return err
		}
		files = append(files, firmwareFile{src, dst, hash, n})
		return nil
	}
	if directory {
		st, err := os.Stat(source)
		if err != nil {
			return err
		}
		if !st.IsDir() {
			return fail("invalid_firmware", "select an extracted firmware directory")
		}
		err = filepath.WalkDir(source, func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := noLinks(path); err != nil {
				return err
			}
			if d.IsDir() {
				return nil
			}
			rel, err := filepath.Rel(source, path)
			if err != nil {
				return err
			}
			if r.Kind == "switch-firmware" && (!strings.EqualFold(filepath.Ext(rel), ".nca") || filepath.Base(rel) != rel) {
				return fail("invalid_firmware", "Switch firmware must be a flat directory of NCA files")
			}
			return add(path, filepath.Join(destination, rel))
		})
		if err != nil {
			return err
		}
	} else {
		if err = add(source, destination); err != nil {
			return err
		}
	}
	if len(files) == 0 {
		return fail("invalid_firmware", "firmware directory is empty")
	}
	if r.Kind == "switch-keys" {
		mirror := files[0]
		mirror.target = filepath.Join(p.runtime, "user", "keys", "prod.keys")
		files = append(files, mirror)
		total += mirror.size
	}
	// Validate every existing destination before publishing any files. A different
	// BIOS/key/firmware is an explicit conflict, never an overwrite or reset.
	for _, file := range files {
		if err = noLinks(file.target); err != nil {
			return err
		}
		if _, e := os.Lstat(file.target); e == nil {
			if err = verifyFile(ctx, file.target, file.hash, file.size); err != nil {
				return fail("firmware_conflict", "different firmware already exists; it has been preserved: %s", file.target)
			}
		} else if !os.IsNotExist(e) {
			return e
		}
	}
	if err = m.checkSpace(p.paths.Firmware, total); err != nil {
		return err
	}
	if err = m.phase(ctx, op, "copying_firmware"); err != nil {
		return err
	}
	for _, file := range files {
		if _, e := os.Lstat(file.target); e == nil {
			continue
		}
		if err = m.mkdirProfilePath(p, filepath.Dir(file.target)); err != nil {
			return err
		}
		// One journal-named partial on the destination volume. Startup cleanup
		// can find it without scanning or touching user files.
		base := p.paths.Firmware
		if contained(p.paths.Settings, file.target) {
			base = p.paths.Settings
		}
		if err = m.checkSpace(base, file.size); err != nil {
			return err
		}
		temp := filepath.Join(base, ".firmware-"+op+".partial")
		if err = noLinks(temp); err != nil {
			return err
		}
		if err = os.Remove(temp); err != nil && !os.IsNotExist(err) {
			return err
		}
		err = copyExclusive(ctx, file.source, temp, file.hash, file.size)
		if err == nil {
			if _, e := os.Lstat(file.target); !os.IsNotExist(e) {
				err = fail("firmware_conflict", "destination appeared during import; original preserved")
			} else {
				err = os.Rename(temp, file.target)
			}
		}
		_ = os.Remove(temp)
		if err != nil {
			return err
		}
	}
	result, _ := json.Marshal(p.status())
	_, err = m.db.ExecContext(ctx, "UPDATE operations SET result_json=? WHERE id=?", string(result), op)
	return err
}

// Stage only this operation's files under the owned cache. The shared downloader
// enforces the cabinet's host allowlist, byte limit and SHA-256 before extraction.
func (m *Manager) acquireFirmware(ctx context.Context, op string, r FirmwareRequest) (source string, cleanup func(), err error) {
	d := r.Download
	if d == nil || !digest.MatchString(d.SHA256) || d.Bytes < 1 || d.Bytes > 8*1024*1024*1024 {
		return "", nil, fail("invalid_firmware", "firmware download requires size and SHA-256")
	}
	valid := d.Format == "zip" && (r.Kind == "bios" || r.Kind == "switch-keys" || r.Kind == "switch-firmware") ||
		d.Format == "bin" && r.Kind == "bios" || d.Format == "keys" && r.Kind == "switch-keys" || d.Format == "pup" && r.Kind == "ps3-pup"
	if !valid {
		return "", nil, fail("invalid_firmware", "unsupported firmware download format for this kind")
	}
	s, err := m.configured(ctx)
	if err != nil {
		return "", nil, err
	}
	if err = allowedURL(d.URL, s.DownloadHosts); err != nil {
		return "", nil, err
	}
	root, err := m.openOwned(s.Paths.Cache)
	if err != nil {
		return "", nil, err
	}
	base := ".firmware-" + op
	cleanup = func() {
		_ = root.Remove(base + ".partial")
		_ = root.Remove(base + ".download")
		_ = root.RemoveAll(base + ".stage")
		_ = root.Close()
	}
	defer func() {
		if err != nil {
			cleanup()
		}
	}()
	if err = m.phase(ctx, op, "downloading_firmware"); err != nil {
		return "", cleanup, err
	}
	s.Paths.ROMs = s.Paths.Cache
	e := Entry{SHA256: d.SHA256, Bytes: d.Bytes, Source: Source{Kind: "download", URL: d.URL}}
	if err = m.acquireOnce(ctx, s, root, e, base+".partial", base+".download"); err != nil {
		return "", cleanup, err
	}
	source = filepath.Join(s.Paths.Cache, base+".download")
	if d.Format != "zip" {
		return source, cleanup, nil
	}
	if err = m.phase(ctx, op, "extracting_firmware"); err != nil {
		return "", cleanup, err
	}
	if err = root.Mkdir(base+".stage", 0700); err != nil {
		return "", cleanup, err
	}
	stage := filepath.Join(s.Paths.Cache, base+".stage")
	source, err = m.extractFirmware(ctx, source, stage, r.Kind)
	return source, cleanup, err
}

func (m *Manager) extractFirmware(ctx context.Context, archive, stage, kind string) (string, error) {
	z, err := zip.OpenReader(archive)
	if err != nil {
		return "", fail("invalid_firmware", "cannot read firmware ZIP")
	}
	defer z.Close()
	if len(z.File) == 0 || len(z.File) > 20000 {
		return "", fail("invalid_firmware", "firmware archive entry count exceeds limit")
	}
	var selected []*zip.File
	var total int64
	seen := map[string]bool{}
	parent := ""
	for _, f := range z.File {
		name := strings.TrimSuffix(f.Name, "/")
		if !emucatalog.SafeName(name) || (!f.Mode().IsRegular() && !f.Mode().IsDir()) || seen[strings.ToLower(name)] {
			return "", fail("unsafe_archive", "firmware archive contains an unsafe or duplicate path")
		}
		seen[strings.ToLower(name)] = true
		if f.UncompressedSize64 > 2*1024*1024*1024 {
			return "", fail("invalid_firmware", "firmware archive member exceeds 2 GiB")
		}
		total += int64(f.UncompressedSize64)
		if total > 8*1024*1024*1024 {
			return "", fail("invalid_firmware", "extracted firmware exceeds 8 GiB")
		}
		if f.Mode().IsDir() {
			continue
		}
		match := kind == "switch-keys" && strings.EqualFold(path.Base(name), "prod.keys") ||
			kind == "switch-firmware" && strings.EqualFold(path.Ext(name), ".nca") || kind == "bios" && strings.EqualFold(path.Ext(name), ".bin")
		if match {
			if len(selected) > 0 && path.Dir(name) != parent {
				return "", fail("invalid_firmware", "firmware files must share one archive directory")
			}
			parent = path.Dir(name)
			selected = append(selected, f)
		}
	}
	if len(selected) == 0 || (kind != "switch-firmware" && len(selected) != 1) {
		return "", fail("invalid_firmware", "archive must contain one BIOS/prod.keys file or one directory of NCAs")
	}
	if err = m.checkSpace(stage, total); err != nil {
		return "", err
	}
	root, err := os.OpenRoot(stage)
	if err != nil {
		return "", err
	}
	defer root.Close()
	for _, f := range selected {
		in, err := f.Open()
		if err != nil {
			return "", err
		}
		out, err := root.OpenFile(strings.ToLower(path.Base(f.Name)), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			in.Close()
			return "", err
		}
		_, n, copyErr := hashStream(ctx, in, out, int64(f.UncompressedSize64), func() error { return m.checkSpace(stage, 256*1024) })
		in.Close()
		if copyErr == nil {
			copyErr = out.Sync()
		}
		closeErr := out.Close()
		if copyErr != nil {
			return "", copyErr
		}
		if closeErr != nil {
			return "", closeErr
		}
		if n != int64(f.UncompressedSize64) {
			return "", fail("size_mismatch", "firmware archive member size differs")
		}
	}
	if kind == "switch-firmware" {
		return stage, nil
	}
	return filepath.Join(stage, strings.ToLower(path.Base(selected[0].Name))), nil
}

func validSwitchKeys(body []byte) bool {
	for _, line := range strings.Split(string(body), "\n") {
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		if key != "header_key" && !strings.HasPrefix(key, "master_key_") {
			continue
		}
		decoded, err := hex.DecodeString(strings.TrimSpace(value))
		if err == nil && ((key == "header_key" && len(decoded) == 32) || (strings.HasPrefix(key, "master_key_") && len(decoded) == 16)) {
			return true
		}
	}
	return false
}
