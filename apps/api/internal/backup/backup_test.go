package backup_test

import (
	"archive/tar"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"invoice-studio/api/internal/backup"
	"invoice-studio/api/internal/db/dbq"
	"invoice-studio/api/internal/platform/database"
	"invoice-studio/api/internal/platform/database/dbtest"
	"invoice-studio/api/internal/platform/jobs"
)

func TestParseSchedule(t *testing.T) {
	at := func(s string) time.Time {
		v, err := time.Parse(time.RFC3339, s)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	for _, tc := range []struct{ in, from, want string }{
		{"hourly", "2026-12-26T10:20:00Z", "2026-12-26T11:00:00Z"},
		{"daily", "2026-12-26T01:00:00Z", "2026-12-26T02:00:00Z"},
		{"daily", "2026-12-26T02:00:00Z", "2026-12-27T02:00:00Z"},
		{"DAILY", "2026-12-26T23:59:00Z", "2026-12-27T02:00:00Z"},
		{"weekly", "2026-12-26T10:00:00Z", "2026-12-27T02:00:00Z"}, // 2026-12-27 is a Sunday
		{"weekly", "2026-12-27T03:00:00Z", "2027-01-03T02:00:00Z"},
		{"12h", "2026-12-26T10:00:00Z", "2026-12-26T22:00:00Z"},
	} {
		s, err := backup.ParseSchedule(tc.in)
		if err != nil || s == nil {
			t.Fatalf("%s: %v, %v", tc.in, s, err)
		}
		if got := s.Next(at(tc.from)); !got.Equal(at(tc.want)) {
			t.Errorf("%s from %s: next = %s, want %s", tc.in, tc.from, got.Format(time.RFC3339), tc.want)
		}
	}
	for _, off := range []string{"", "off", "Never"} {
		if s, err := backup.ParseSchedule(off); s != nil || err != nil {
			t.Errorf("%q: got %v, %v; want nil schedule", off, s, err)
		}
	}
	for _, bad := range []string{"fortnightly", "5s", "-1h", "12"} {
		if _, err := backup.ParseSchedule(bad); err == nil {
			t.Errorf("%q: want an error", bad)
		}
	}
}

// pgTools skips the test when PostgreSQL client tools are not installed.
func pgTools(t *testing.T) {
	t.Helper()
	for _, bin := range []string{"pg_dump", "pg_restore"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skipf("%s not installed (install the PostgreSQL 19 client tools to run this test)", bin)
		}
	}
}

// env is a source database with data, plus helpers to make empty targets.
type env struct {
	t     *testing.T
	pool  *pgxpool.Pool
	url   string
	files string
}

func newEnv(t *testing.T) *env {
	t.Helper()
	pgTools(t)
	pool := dbtest.New(t)
	e := &env{t: t, pool: pool, url: pool.Config().ConnString(), files: filepath.Join(t.TempDir(), "files")}
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `INSERT INTO owner (email, name, password_hash) VALUES ('owner@example.com', 'Test Owner', 'x')`); err != nil {
		t.Fatal(err)
	}
	e.writeFile("logos/abc.png", "logo bytes")
	e.writeFile("documents/2026/inv-1.pdf", "pdf bytes")
	return e
}

func (e *env) writeFile(rel, content string) {
	p := filepath.Join(e.files, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		e.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) service(url, files, dir string) *backup.Service {
	return backup.New(backup.Config{
		Dir: dir, FilesDir: files, DatabaseURL: url, AppVersion: "test-1.2.3", Retention: 2,
	}, e.poolFor(url), nil, nil)
}

func (e *env) poolFor(url string) *pgxpool.Pool {
	if url == e.url {
		return e.pool
	}
	p, err := database.Open(context.Background(), url)
	if err != nil {
		e.t.Fatal(err)
	}
	e.t.Cleanup(p.Close)
	return p
}

// emptyDB creates a database with no tables and returns its URL.
func (e *env) emptyDB() string {
	e.t.Helper()
	name := fmt.Sprintf("restore_%d", time.Now().UnixNano())
	if _, err := e.pool.Exec(context.Background(), "CREATE DATABASE "+name); err != nil {
		e.t.Fatal(err)
	}
	e.t.Cleanup(func() {
		_, _ = e.pool.Exec(context.Background(), "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)")
	})
	return strings.Replace(e.url, "/"+e.pool.Config().ConnConfig.Database, "/"+name, 1)
}

func TestBackupAndRestoreRoundTrip(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	backupDir := filepath.Join(t.TempDir(), "backups")

	res, err := e.service(e.url, e.files, backupDir).Create(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(res.Filename, "invoice-studio-") || !strings.HasSuffix(res.Filename, ".tar") {
		t.Fatalf("filename = %q", res.Filename)
	}
	if info, _ := os.Stat(res.Path); info == nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("archive missing or not private: %v", info)
	}
	if left, _ := filepath.Glob(filepath.Join(backupDir, ".*")); len(left) > 0 {
		t.Fatalf("temporary files left behind: %v", left)
	}

	m, err := backup.ReadManifest(res.Path)
	if err != nil {
		t.Fatal(err)
	}
	latest, _ := database.LatestMigration()
	if m.AppVersion != "test-1.2.3" || m.MigrationVersion != latest || m.FileCount != 2 || m.Format != backup.ArchiveFormat || m.PostgresVersion == "" {
		t.Fatalf("manifest = %+v (latest migration %d)", m, latest)
	}

	// Restore into a fresh database and an empty data directory.
	targetURL := e.emptyDB()
	targetFiles := filepath.Join(t.TempDir(), "data", "files")
	target := e.service(targetURL, targetFiles, filepath.Join(t.TempDir(), "b"))
	if _, err := target.Restore(ctx, res.Path, backup.RestoreOptions{}); err != nil {
		t.Fatal(err)
	}
	tp := e.poolFor(targetURL)
	var email string
	if err := tp.QueryRow(ctx, `SELECT email FROM owner`).Scan(&email); err != nil || email != "owner@example.com" {
		t.Fatalf("restored owner = %q, %v", email, err)
	}
	if v, err := database.CurrentMigration(ctx, tp); err != nil || v != latest {
		t.Fatalf("restored migration = %d, %v; want %d", v, err, latest)
	}
	for rel, want := range map[string]string{"logos/abc.png": "logo bytes", "documents/2026/inv-1.pdf": "pdf bytes"} {
		got, err := os.ReadFile(filepath.Join(targetFiles, filepath.FromSlash(rel)))
		if err != nil || string(got) != want {
			t.Fatalf("restored %s = %q, %v; want %q", rel, got, err, want)
		}
	}
	// The job queue's tables are in place too.
	if _, err := tp.Exec(ctx, `SELECT 1 FROM river_job LIMIT 1`); err != nil {
		t.Fatalf("river tables after restore: %v", err)
	}
}

func TestRestoreRefusesNonEmptyTargetsUnlessForced(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	res, err := e.service(e.url, e.files, t.TempDir()).Create(ctx)
	if err != nil {
		t.Fatal(err)
	}

	// A database that already has tables (the source itself).
	other := filepath.Join(t.TempDir(), "files")
	svc := e.service(e.url, other, t.TempDir())
	if _, err := svc.Restore(ctx, res.Path, backup.RestoreOptions{}); !errors.Is(err, backup.ErrNotEmpty) {
		t.Fatalf("restore into a database with tables: err = %v, want ErrNotEmpty", err)
	}
	var owners int
	_ = e.pool.QueryRow(ctx, `SELECT count(*) FROM owner`).Scan(&owners)
	if owners != 1 {
		t.Fatalf("refused restore changed the database: %d owners", owners)
	}

	// An empty database but a files directory with something in it.
	url := e.emptyDB()
	busy := filepath.Join(t.TempDir(), "files")
	if err := os.MkdirAll(busy, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(busy, "keep.txt"), []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	svc = e.service(url, busy, t.TempDir())
	if _, err := svc.Restore(ctx, res.Path, backup.RestoreOptions{}); !errors.Is(err, backup.ErrNotEmpty) {
		t.Fatalf("restore into a non-empty files directory: err = %v, want ErrNotEmpty", err)
	}
	if _, err := os.Stat(filepath.Join(busy, "keep.txt")); err != nil {
		t.Fatalf("refused restore touched the files: %v", err)
	}

	// --force replaces both.
	e.writeFile("logos/new-since-backup.png", "added after the backup")
	if _, err := e.pool.Exec(ctx, `INSERT INTO app_settings (key, value) VALUES ('after-backup', '1')`); err != nil {
		t.Fatal(err)
	}
	if _, err := e.service(e.url, e.files, t.TempDir()).Restore(ctx, res.Path, backup.RestoreOptions{Force: true}); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM app_settings WHERE key = 'after-backup'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("forced restore kept data added after the backup: %d, %v", n, err)
	}
	if _, err := os.Stat(filepath.Join(e.files, "logos", "new-since-backup.png")); !os.IsNotExist(err) {
		t.Fatalf("forced restore kept a file added after the backup: %v", err)
	}
	if got, err := os.ReadFile(filepath.Join(e.files, "logos", "abc.png")); err != nil || string(got) != "logo bytes" {
		t.Fatalf("forced restore lost a backed-up file: %q, %v", got, err)
	}
}

// archive builds a small archive by hand, for the checks that reject bad ones.
func archive(t *testing.T, m backup.Manifest, dump string, extra map[string]string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "x.tar")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	tw := tar.NewWriter(f)
	add := func(name, body string) {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: int64(len(body))}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	sum := sha256.Sum256([]byte(dump))
	if m.DumpSHA256 == "" {
		m.DumpSHA256 = hex.EncodeToString(sum[:])
	}
	raw, _ := json.Marshal(m)
	add("manifest.json", string(raw))
	add("database.dump", dump)
	for k, v := range extra {
		add(k, v)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestRestoreRejectsBadArchives(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	latest, _ := database.LatestMigration()
	good := backup.Manifest{Format: backup.ArchiveFormat, AppVersion: "9.9.9", MigrationVersion: latest}
	files := func() string { return filepath.Join(t.TempDir(), "files") }

	for name, tc := range map[string]struct {
		path string
		want string
	}{
		"newer than this app": {archive(t, backup.Manifest{Format: backup.ArchiveFormat, AppVersion: "9.9.9", MigrationVersion: latest + 1}, "d", nil), "upgrade Invoice Studio"},
		"unknown format":      {archive(t, backup.Manifest{Format: 99, MigrationVersion: latest}, "d", nil), "archive format 99"},
		"damaged dump":        {archive(t, backup.Manifest{Format: backup.ArchiveFormat, MigrationVersion: latest, DumpSHA256: strings.Repeat("0", 64)}, "d", nil), "damaged"},
		"path traversal":      {archive(t, good, "d", map[string]string{"files/../../evil": "x"}), "unexpected entry"},
		"stray entry":         {archive(t, good, "d", map[string]string{"etc/passwd": "x"}), "unexpected entry"},
	} {
		t.Run(name, func(t *testing.T) {
			target := e.emptyDB()
			dir := files()
			_, err := e.service(target, dir, t.TempDir()).Restore(ctx, tc.path, backup.RestoreOptions{})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want it to contain %q", err, tc.want)
			}
			var n int
			_ = e.poolFor(target).QueryRow(ctx, `SELECT count(*) FROM pg_tables WHERE schemaname = 'public'`).Scan(&n)
			if n != 0 {
				t.Fatalf("a rejected archive still changed the database (%d tables)", n)
			}
		})
	}

	notTar := filepath.Join(t.TempDir(), "junk")
	_ = os.WriteFile(notTar, []byte("not a backup"), 0o600)
	if _, err := e.service(e.emptyDB(), files(), t.TempDir()).Restore(ctx, notTar, backup.RestoreOptions{}); err == nil {
		t.Fatal("a non-archive file must be rejected")
	}
}

func TestRunNowRecordsOutcomeAndPrunesOldBackups(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	dir := t.TempDir()
	svc := e.service(e.url, e.files, dir) // Retention: 2
	q := dbq.New(e.pool)

	var first string
	for i := range 3 {
		res, err := svc.RunNow(ctx, backup.TriggerCLI)
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			first = res.Filename
		}
		time.Sleep(1100 * time.Millisecond) // archive names have one-second resolution
	}
	rows, err := q.BackupsList(ctx, 10)
	if err != nil || len(rows) != 2 {
		t.Fatalf("rows after retention = %d, %v; want 2", len(rows), err)
	}
	for _, r := range rows {
		if r.Status != backup.StatusSucceeded || r.Trigger != backup.TriggerCLI || r.Filename == nil || r.SizeBytes == nil || *r.SizeBytes == 0 {
			t.Fatalf("row = %+v", r)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, first)); !os.IsNotExist(err) {
		t.Fatalf("the oldest archive should have been deleted: %v", err)
	}

	// Deleting an archive by hand shows up as missing.
	if err := os.Remove(filepath.Join(dir, *rows[0].Filename)); err != nil {
		t.Fatal(err)
	}
	listed, err := svc.List(ctx, 10)
	if err != nil || listed[0].Status != backup.StatusMissing {
		t.Fatalf("list after deleting an archive: %v, %v", listed[0].Status, err)
	}
}

func TestFailedBackupIsRecorded(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	svc := backup.New(backup.Config{Dir: t.TempDir(), FilesDir: e.files, DatabaseURL: e.url, PgDump: "pg_dump-does-not-exist"}, e.pool, nil, nil)
	if _, err := svc.RunNow(ctx, backup.TriggerCLI); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("err = %v", err)
	}
	rows, _ := dbq.New(e.pool).BackupsList(ctx, 10)
	if len(rows) != 1 || rows[0].Status != backup.StatusFailed || rows[0].Error == nil || !strings.Contains(*rows[0].Error, "pg_dump-does-not-exist") {
		t.Fatalf("rows = %+v", rows)
	}
}

func TestCatchUpQueuesOnlyAnOverdueBackup(t *testing.T) {
	pool := dbtest.New(t)
	ctx := context.Background()
	if err := jobs.Migrate(ctx, pool, nil); err != nil {
		t.Fatal(err)
	}
	m := jobs.New(pool, nil)
	dir := t.TempDir()
	svc := backup.New(backup.Config{Dir: dir}, pool, m, nil)
	backup.Register(m, svc, nil)
	daily, err := backup.ParseSchedule("daily")
	if err != nil {
		t.Fatal(err)
	}
	catchUp := func(want bool) {
		t.Helper()
		got, err := svc.CatchUp(ctx, daily)
		if err != nil || got != want {
			t.Fatalf("CatchUp = %v, %v; want %v", got, err, want)
		}
	}
	exec := func(sql string) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}

	if got, err := svc.CatchUp(ctx, nil); err != nil || got {
		t.Fatalf("with backups off: CatchUp = %v, %v", got, err)
	}
	catchUp(true)  // never backed up
	catchUp(false) // one is already queued

	exec(`UPDATE backups SET status = 'succeeded'`)
	catchUp(false) // the newest one is recent

	exec(`UPDATE backups SET created_at = now() - interval '25 hours'`)
	catchUp(true) // a scheduled time has passed
}

func TestOnlyOneBackupAtATime(t *testing.T) {
	pool := dbtest.New(t)
	ctx := context.Background()
	if err := jobs.Migrate(ctx, pool, nil); err != nil {
		t.Fatal(err)
	}
	m := jobs.New(pool, nil)
	svc := backup.New(backup.Config{Dir: t.TempDir()}, pool, m, nil)
	backup.Register(m, svc, nil)

	first, err := svc.Request(ctx, backup.TriggerManual)
	if err != nil || first.Status != backup.StatusQueued {
		t.Fatalf("first request: %+v, %v", first, err)
	}
	if _, err := svc.Request(ctx, backup.TriggerManual); !errors.Is(err, backup.ErrBusy) {
		t.Fatalf("second request: err = %v, want ErrBusy", err)
	}
	// A server that stopped mid-backup must not block backups forever.
	if _, err := pool.Exec(ctx, `UPDATE backups SET status = 'running' WHERE id = $1`, first.ID); err != nil {
		t.Fatal(err)
	}
	if err := svc.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Request(ctx, backup.TriggerManual); err != nil {
		t.Fatalf("request after reconcile: %v", err)
	}
}
