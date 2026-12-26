// Package backup creates and restores Invoice Studio backups.
//
// A backup is one tar archive holding a manifest, a pg_dump (custom format) and
// the uploaded files:
//
//	manifest.json    app version, migration version, checksum of the dump
//	database.dump    pg_dump --format=custom
//	files/…          everything under DATA_DIR/files
package backup

import (
	"archive/tar"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

const (
	// ArchiveFormat is bumped when the archive layout changes incompatibly.
	ArchiveFormat = 1

	manifestName = "manifest.json"
	dumpName     = "database.dump"
	filesPrefix  = "files/"
)

// Manifest describes an archive. It is the first entry, so it can be read
// without unpacking the rest.
type Manifest struct {
	Format           int       `json:"format"`
	AppVersion       string    `json:"appVersion"`
	MigrationVersion int64     `json:"migrationVersion"`
	PostgresVersion  string    `json:"postgresVersion"`
	CreatedAt        time.Time `json:"createdAt"`
	DumpSHA256       string    `json:"dumpSha256"`
	FileCount        int       `json:"fileCount"`
}

type fileEntry struct {
	rel  string // slash-separated, relative to the files directory
	size int64
}

// listFiles returns the regular files under dir, ignoring in-progress uploads.
func listFiles(dir string) ([]fileEntry, error) {
	var out []fileEntry
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if p == dir && os.IsNotExist(err) {
				return filepath.SkipAll
			}
			return err
		}
		if !d.Type().IsRegular() || strings.HasPrefix(d.Name(), ".upload-") {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		out = append(out, fileEntry{rel: filepath.ToSlash(rel), size: info.Size()})
		return nil
	})
	return out, err
}

// writeArchive writes the manifest, the dump at dumpPath and the files under
// filesDir to w. The manifest's FileCount is set from what is found.
func writeArchive(w io.Writer, m Manifest, dumpPath, filesDir string) (Manifest, error) {
	files, err := listFiles(filesDir)
	if err != nil {
		return m, fmt.Errorf("list files: %w", err)
	}
	m.FileCount = len(files)
	m.Format = ArchiveFormat
	raw, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return m, err
	}
	tw := tar.NewWriter(w)
	if err := tw.WriteHeader(&tar.Header{Name: manifestName, Mode: 0o600, Size: int64(len(raw)), ModTime: m.CreatedAt}); err != nil {
		return m, err
	}
	if _, err := tw.Write(raw); err != nil {
		return m, err
	}
	if err := addFile(tw, dumpName, dumpPath, m.CreatedAt); err != nil {
		return m, fmt.Errorf("add dump: %w", err)
	}
	for _, f := range files {
		err := addFile(tw, filesPrefix+f.rel, filepath.Join(filesDir, filepath.FromSlash(f.rel)), m.CreatedAt)
		if os.IsNotExist(err) {
			m.FileCount-- // deleted while we were reading: leave it out
			continue
		}
		if err != nil {
			return m, fmt.Errorf("add %s: %w", f.rel, err)
		}
	}
	return m, tw.Close()
}

func addFile(tw *tar.Writer, name, src string, mod time.Time) error {
	f, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: info.Size(), ModTime: mod}); err != nil {
		return err
	}
	_, err = io.Copy(tw, f)
	return err
}

// ReadManifest returns the manifest of the archive at path.
func ReadManifest(archive string) (Manifest, error) {
	f, err := os.Open(archive)
	if err != nil {
		return Manifest{}, err
	}
	defer func() { _ = f.Close() }()
	return readManifest(tar.NewReader(f))
}

func readManifest(tr *tar.Reader) (Manifest, error) {
	var m Manifest
	h, err := tr.Next()
	if err != nil || h.Name != manifestName {
		return m, fmt.Errorf("this is not an Invoice Studio backup (no %s at the start)", manifestName)
	}
	if err := json.NewDecoder(io.LimitReader(tr, 1<<20)).Decode(&m); err != nil {
		return m, fmt.Errorf("read %s: %w", manifestName, err)
	}
	return m, nil
}

// cleanEntry returns the path of a files/ entry relative to the files
// directory, or false when the name is unsafe (absolute, "..", odd characters).
func cleanEntry(name string) (string, bool) {
	rel, ok := strings.CutPrefix(name, filesPrefix)
	if !ok || rel == "" || !fs.ValidPath(rel) || path.Clean(rel) != rel || strings.ContainsRune(rel, '\\') {
		return "", false
	}
	return rel, true
}
