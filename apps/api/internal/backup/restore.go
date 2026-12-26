package backup

import (
	"archive/tar"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"invoice-studio/api/internal/platform/database"
	"invoice-studio/api/internal/platform/jobs"
)

// RestoreOptions tunes Restore.
type RestoreOptions struct {
	// Force replaces an existing database and files directory instead of
	// refusing to run. All current data is lost.
	Force bool
}

// ErrNotEmpty means the target already holds data and Force was not set.
var ErrNotEmpty = errors.New("the database or the files directory already contains data")

// Restore loads the archive at archivePath into the configured database and
// files directory. Run it with the app stopped. It refuses to touch a database
// that already has tables, or a non-empty files directory, unless opts.Force.
func (s *Service) Restore(ctx context.Context, archivePath string, opts RestoreOptions) (Manifest, error) {
	f, err := os.Open(archivePath)
	if err != nil {
		return Manifest{}, err
	}
	defer func() { _ = f.Close() }()
	tr := tar.NewReader(f)

	m, err := readManifest(tr)
	if err != nil {
		return m, err
	}
	if m.Format != ArchiveFormat {
		return m, fmt.Errorf("this backup uses archive format %d, but this version of Invoice Studio reads format %d: restore it with the version that made it (%s)", m.Format, ArchiveFormat, m.AppVersion)
	}
	latest, err := database.LatestMigration()
	if err != nil {
		return m, err
	}
	if m.MigrationVersion > latest {
		return m, fmt.Errorf("this backup is from a newer version (%s, migration %d) than this app (migration %d): upgrade Invoice Studio, then restore", m.AppVersion, m.MigrationVersion, latest)
	}
	conn, err := parsePGConn(s.cfg.DatabaseURL)
	if err != nil {
		return m, err
	}

	if !opts.Force {
		if n, err := s.tableCount(ctx); err != nil {
			return m, err
		} else if n > 0 {
			return m, fmt.Errorf("%w: the database already has %d tables. Restore into an empty database, or add --force to replace everything", ErrNotEmpty, n)
		}
		if entries, _ := os.ReadDir(s.cfg.FilesDir); len(entries) > 0 {
			return m, fmt.Errorf("%w: %s is not empty. Use an empty data directory, or add --force to replace everything", ErrNotEmpty, s.cfg.FilesDir)
		}
	}

	// Unpack next to the files directory, so the final move is a rename.
	parent := filepath.Dir(s.cfg.FilesDir)
	if err := os.MkdirAll(parent, 0o750); err != nil {
		return m, err
	}
	work, err := os.MkdirTemp(parent, ".restore-")
	if err != nil {
		return m, err
	}
	defer func() { _ = os.RemoveAll(work) }()
	dumpPath, err := extract(tr, m, work)
	if err != nil {
		return m, err
	}

	if opts.Force {
		if _, err := s.pool.Exec(ctx, `DROP SCHEMA public CASCADE; CREATE SCHEMA public`); err != nil {
			return m, fmt.Errorf("clear the database: %w", err)
		}
	}
	dump, err := os.Open(dumpPath)
	if err != nil {
		return m, err
	}
	defer func() { _ = dump.Close() }()
	if err := conn.run(ctx, s.cfg.PgRestore,
		[]string{"--no-owner", "--no-privileges", "--exit-on-error", "--single-transaction", "--dbname=" + conn.dbname},
		dump, nil); err != nil {
		return m, err
	}

	// Swap the files into place.
	restored := filepath.Join(work, "files")
	if _, err := os.Stat(restored); err != nil {
		if err := os.MkdirAll(restored, 0o750); err != nil {
			return m, err
		}
	}
	if err := os.RemoveAll(s.cfg.FilesDir); err != nil {
		return m, fmt.Errorf("replace files: %w", err)
	}
	if err := os.Rename(restored, s.cfg.FilesDir); err != nil {
		return m, fmt.Errorf("replace files: %w", err)
	}

	// A backup from an older version needs the newer schema.
	if err := database.Migrate(ctx, s.pool, s.log); err != nil {
		return m, fmt.Errorf("restored, but upgrading the database failed: %w", err)
	}
	if err := jobs.Migrate(ctx, s.pool, s.log); err != nil {
		return m, fmt.Errorf("restored, but upgrading the job queue failed: %w", err)
	}
	if err := s.Reconcile(ctx); err != nil {
		return m, err
	}
	return m, nil
}

func (s *Service) tableCount(ctx context.Context) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `
		SELECT count(*) FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = 'public' AND c.relkind IN ('r', 'p', 'v', 'm')`).Scan(&n)
	return n, err
}

// extract unpacks the dump and the files into dir, checking the dump's checksum.
func extract(tr *tar.Reader, m Manifest, dir string) (dumpPath string, err error) {
	hash := sha256.New()
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return "", fmt.Errorf("read backup: %w", err)
		}
		if h.Typeflag != tar.TypeReg {
			return "", fmt.Errorf("unexpected entry %q in the backup", h.Name)
		}
		switch rel, isFile := cleanEntry(h.Name); {
		case h.Name == dumpName:
			dumpPath = filepath.Join(dir, dumpName)
			if err := writeTo(dumpPath, io.TeeReader(tr, hash)); err != nil {
				return "", err
			}
		case isFile:
			dst := filepath.Join(dir, "files", filepath.FromSlash(rel))
			if err := os.MkdirAll(filepath.Dir(dst), 0o750); err != nil {
				return "", err
			}
			if err := writeTo(dst, tr); err != nil {
				return "", err
			}
		default:
			return "", fmt.Errorf("unexpected entry %q in the backup", h.Name)
		}
	}
	if dumpPath == "" {
		return "", errors.New("the backup has no database dump: it is incomplete")
	}
	if got := hex.EncodeToString(hash.Sum(nil)); got != m.DumpSHA256 {
		return "", errors.New("the database dump in this backup is damaged (checksum mismatch): use another backup")
	}
	return dumpPath, nil
}

func writeTo(path string, r io.Reader) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, r); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}
