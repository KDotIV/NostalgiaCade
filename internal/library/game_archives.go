package library

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"database/sql"
	"errors"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/KdotIV/NostalgiaCade/internal/emucatalog"
	"github.com/bodgit/sevenzip"
	"github.com/nwaples/rardecode/v2"
)

const maxGameBytes int64 = 128 * 1024 * 1024 * 1024
const maxArchiveExtras int64 = 64 * 1024 * 1024

// Archives are transport containers. Emulator format checks always apply to
// the extracted member, never to a renamed archive.
func gameArchiveFormat(filename string) string {
	name := strings.ToLower(filename)
	for _, ext := range []string{".zip", ".7z", ".rar", ".tar.gz", ".tgz", ".tagz"} {
		if strings.HasSuffix(name, ext) {
			if ext == ".tgz" || ext == ".tagz" {
				return ".tar.gz"
			}
			return ext
		}
	}
	return ""
}

func validateArtifactRecord(a artifact) error {
	if !digest.MatchString(a.Hash) || a.Bytes <= 0 || a.Bytes > maxGameBytes {
		return fail("unsafe_inventory", "invalid managed game metadata")
	}
	if format := gameArchiveFormat(a.ID); format != "" {
		archiveHash := strings.TrimSuffix(a.ID, format)
		ext, err := supportedExtension(filepath.Base(a.Path))
		if err != nil || !digest.MatchString(archiveHash) || a.Path != "content/"+a.ID+"-"+a.Hash+ext {
			return fail("unsafe_inventory", "invalid extracted game path")
		}
		return nil
	}
	ext, err := supportedExtension(a.ID)
	if err != nil || a.ID != a.Hash+ext || a.Path != "content/"+a.ID {
		return fail("unsafe_inventory", "invalid managed game path")
	}
	return nil
}

func (m *Manager) entryArtifact(ctx context.Context, e Entry) (artifact, error) {
	if gameArchiveFormat(e.Filename) == "" {
		return artifact{artifactName(e), contentName(e), e.SHA256, e.Bytes}, nil
	}
	var a artifact
	err := m.db.QueryRowContext(ctx, "SELECT id,relative_path,sha256,size_bytes FROM installed_artifacts WHERE id=? AND kind='game'", artifactName(e)).Scan(&a.ID, &a.Path, &a.Hash, &a.Bytes)
	if err != nil {
		return a, err
	}
	if err = validateArtifactRecord(a); err != nil {
		return a, err
	}
	if e.InstalledBytes > 0 && a.Bytes != e.InstalledBytes {
		return a, fail("size_mismatch", "installed image size differs from manifest")
	}
	return a, nil
}

func (m *Manager) managedTarget(ctx context.Context, s Setup, e Entry) (artifact, bool, error) {
	a, err := m.entryArtifact(ctx, e)
	if errors.Is(err, sql.ErrNoRows) {
		return a, false, nil
	}
	if err != nil {
		return a, false, err
	}
	info, err := os.Lstat(filepath.Join(s.Paths.ROMs, a.Path))
	if errors.Is(err, os.ErrNotExist) {
		return a, false, nil
	}
	if err != nil {
		return a, false, err
	}
	if !info.Mode().IsRegular() || isReparse(info) || info.Size() != a.Bytes {
		return a, false, fail("content_changed", "managed target file is invalid; resolve it before switching")
	}
	return a, true, nil
}

// The local artifact ID remains tied to the verified archive hash; its existing
// inventory fields describe the extracted image. Journal before rename so an
// interrupted install is retryable without an untracked permanent file.
func (m *Manager) acquireArchive(ctx context.Context, s Setup, root *os.Root, e Entry, operation string) error {
	var adapter string
	if err := m.db.QueryRowContext(ctx, "SELECT adapter FROM emulator_profiles WHERE id=?", e.EmulatorID).Scan(&adapter); err != nil {
		return err
	}
	a, exists, err := m.managedTarget(ctx, s, e)
	if err != nil {
		return err
	}
	if exists {
		if err = validateAdapterFormat(adapter, filepath.Base(a.Path), false); err != nil {
			return err
		}
		return verifyFile(ctx, filepath.Join(s.Paths.ROMs, a.Path), a.Hash, a.Bytes)
	}
	if err = m.checkSpace(s.Paths.ROMs, e.Bytes+e.InstalledBytes); err != nil {
		return err
	}
	archiveName := "content/.archive-" + operation
	stageName := "content/.extract-" + operation
	defer root.Remove(archiveName)
	defer root.Remove(stageName)
	for _, name := range []string{archiveName, stageName} {
		if err = root.Remove(name); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	if err = m.acquireFile(ctx, s, root, e, operation, archiveName); err != nil {
		return err
	}
	if err = m.phase(ctx, operation, "extracting_archive"); err != nil {
		return err
	}
	archive, err := root.Open(archiveName)
	if err != nil {
		return err
	}
	defer archive.Close()
	out, err := root.OpenFile(stageName, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	image, err := m.extractGameArchive(ctx, archive, gameArchiveFormat(e.Filename), adapter, e.InstalledBytes, out, s.Paths.ROMs)
	if err == nil {
		err = out.Sync()
	}
	closeErr := out.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	a = artifact{ID: artifactName(e), Hash: image.hash, Bytes: image.bytes}
	a.Path = "content/" + a.ID + "-" + a.Hash + strings.ToLower(filepath.Ext(image.name))
	if err = validateArtifactRecord(a); err != nil {
		return err
	}
	if _, err = m.db.ExecContext(ctx, "INSERT INTO installed_artifacts(id,sha256,kind,relative_path,size_bytes) VALUES(?,?,'game',?,?) ON CONFLICT(id) DO NOTHING", a.ID, a.Hash, a.Path, a.Bytes); err != nil {
		return err
	}
	stored, err := m.entryArtifact(ctx, e)
	if err != nil {
		return err
	}
	if stored != a {
		return fail("content_changed", "archive inventory differs from the verified extracted image")
	}
	if info, err := root.Lstat(a.Path); err == nil {
		if !info.Mode().IsRegular() || isReparse(info) {
			return fail("unsafe_path", "extracted target is not a regular file")
		}
		return verifyFile(ctx, filepath.Join(s.Paths.ROMs, a.Path), a.Hash, a.Bytes)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return root.Rename(stageName, a.Path)
}

type gameImage struct {
	name, hash string
	bytes      int64
}
type gameMember struct {
	name   string
	mode   os.FileMode
	size   int64
	unsafe bool
}
type archiveVisitor func(gameMember, func() (io.ReadCloser, error)) error

func (m *Manager) extractGameArchive(ctx context.Context, file *os.File, format, adapter string, expected int64, out io.Writer, disk string) (gameImage, error) {
	var image gameImage
	seen := map[string]bool{}
	var total, extras int64
	count := 0
	err := walkGameArchive(ctx, file, format, func(member gameMember, open func() (io.ReadCloser, error)) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		count++
		if count > 20000 {
			return fail("invalid_archive", "archive has too many entries")
		}
		name := strings.TrimSuffix(member.name, "/")
		for strings.HasPrefix(name, "./") {
			name = strings.TrimPrefix(name, "./")
		}
		if (name == "." || name == "") && member.mode.IsDir() && !member.unsafe {
			return nil
		}
		if member.unsafe || !emucatalog.SafeName(name) || (!member.mode.IsRegular() && !member.mode.IsDir()) {
			return fail("unsafe_archive", "archive contains an unsafe path, link or special file")
		}
		if seen[strings.ToLower(name)] {
			return fail("unsafe_archive", "archive contains duplicate paths")
		}
		seen[strings.ToLower(name)] = true
		if member.size < 0 || member.size > maxGameBytes || total > maxGameBytes-member.size {
			return fail("invalid_archive", "archive exceeds the 128 GiB unpacked limit")
		}
		total += member.size
		if member.mode.IsDir() {
			return nil
		}
		playable := gameArchiveFormat(name) == "" && validateAdapterFormat(adapter, path.Base(name), false) == nil
		if playable {
			if image.name != "" {
				return fail("ambiguous_archive", "archive contains multiple playable images; use one game image per artifact")
			}
			if member.size <= 0 || (expected > 0 && member.size != expected) {
				return fail("size_mismatch", "archive image differs from installedBytes")
			}
			if err := m.checkSpace(disk, member.size); err != nil {
				return err
			}
			image.name = name
		} else {
			extras += member.size
			if extras > maxArchiveExtras {
				return fail("invalid_archive", "archive contains more than 64 MiB of non-game data")
			}
		}
		reader, err := open()
		if err != nil {
			return err
		}
		var target io.Writer
		if playable {
			target = out
		}
		hash, n, err := hashStream(ctx, reader, target, member.size, func() error { return m.checkSpace(disk, 256*1024) })
		closeErr := reader.Close()
		if err == nil {
			err = closeErr
		}
		if err != nil {
			return err
		}
		if n != member.size {
			return fail("size_mismatch", "archive member is truncated")
		}
		if playable {
			image.hash = hash
			image.bytes = n
		}
		return nil
	})
	if err != nil {
		return gameImage{}, err
	}
	if image.name == "" {
		return image, fail("unsupported_format", "archive contains no self-contained image supported by this emulator")
	}
	return image, nil
}

type contextReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r contextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(p)
}

type contextReaderAt struct {
	ctx    context.Context
	reader io.ReaderAt
}

func (r contextReaderAt) ReadAt(p []byte, offset int64) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.ReadAt(p, offset)
}

func walkGameArchive(ctx context.Context, file *os.File, format string, visit archiveVisitor) error {
	switch format {
	case ".zip":
		info, err := file.Stat()
		if err != nil {
			return err
		}
		r, err := zip.NewReader(contextReaderAt{ctx, file}, info.Size())
		if err != nil {
			return err
		}
		if len(r.File) > 20000 {
			return fail("invalid_archive", "archive has too many entries")
		}
		for _, f := range r.File {
			if f.UncompressedSize64 > uint64(maxGameBytes) {
				return fail("invalid_archive", "archive member exceeds 128 GiB")
			}
			// The shared visitor checks paths, types, sizes and available space.
			// Reading every member to EOF also verifies its ZIP CRC checksum.
			if err = visit(gameMember{f.Name, f.Mode(), int64(f.UncompressedSize64), f.Flags&1 != 0}, f.Open); err != nil {
				return err
			}
		}
		return nil
	case ".7z":
		info, err := file.Stat()
		if err != nil {
			return err
		}
		r, err := sevenzip.NewReader(contextReaderAt{ctx, file}, info.Size())
		if err != nil {
			return err
		}
		if len(r.File) > 20000 {
			return fail("invalid_archive", "archive has too many entries")
		}
		for _, f := range r.File {
			if f.UncompressedSize > uint64(maxGameBytes) {
				return fail("invalid_archive", "archive member exceeds 128 GiB")
			}
			if err = visit(gameMember{f.Name, f.Mode(), int64(f.UncompressedSize), false}, f.Open); err != nil {
				return err
			}
		}
		return nil
	case ".rar":
		// NewReader takes one stream, so it cannot open another volume or a path
		// mentioned by the archive. Passwords and redirects are never followed.
		r, err := rardecode.NewReader(contextReader{ctx, file}, rardecode.MaxDictionarySize(256*1024*1024))
		if err != nil {
			return err
		}
		for {
			h, err := r.Next()
			if err == io.EOF {
				return nil
			}
			if err != nil {
				return err
			}
			if err = visit(gameMember{h.Name, h.Mode(), h.UnPackedSize, h.Encrypted || h.HeaderEncrypted || h.UnKnownSize || h.LinkType != rardecode.LinkTypeNone}, func() (io.ReadCloser, error) { return io.NopCloser(r), nil }); err != nil {
				return err
			}
		}
	case ".tar.gz":
		gz, err := gzip.NewReader(contextReader{ctx, file})
		if err != nil {
			return err
		}
		defer gz.Close()
		r := tar.NewReader(gz)
		for {
			h, err := r.Next()
			if err == io.EOF {
				// Finish the gzip trailer/checksum, allowing bounded tar padding.
				padding, err := io.ReadAll(io.LimitReader(contextReader{ctx, gz}, 1024*1024+1))
				if err != nil {
					return err
				}
				if len(padding) > 1024*1024 {
					return fail("invalid_archive", "unexpected data after tar archive")
				}
				for _, b := range padding {
					if b != 0 {
						return fail("invalid_archive", "unexpected data after tar archive")
					}
				}
				return nil
			}
			if err != nil {
				return err
			}
			unsafe := h.Typeflag != tar.TypeReg && h.Typeflag != tar.TypeRegA && h.Typeflag != tar.TypeDir
			for key := range h.PAXRecords {
				if strings.HasPrefix(key, "GNU.sparse.") {
					unsafe = true
				}
			}
			if err = visit(gameMember{h.Name, h.FileInfo().Mode(), h.Size, unsafe}, func() (io.ReadCloser, error) { return io.NopCloser(r), nil }); err != nil {
				return err
			}
		}
	}
	return fail("unsupported_format", "expected zip, 7z, rar or tar+gzip archive")
}
