package httpapi

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/riverqueue/river"

	"invoice-studio/api/internal/backup"
	"invoice-studio/api/internal/db/dbq"
)

type fakeQueue struct{ queued []river.JobArgs }

func (f *fakeQueue) Enqueue(_ context.Context, a river.JobArgs) error {
	f.queued = append(f.queued, a)
	return nil
}

func backupServer(t *testing.T) (*testServer, *fakeQueue, string) {
	t.Helper()
	ts := newTestServer(t)
	q := &fakeQueue{}
	dir := t.TempDir()
	ts.d.Backups = backup.New(backup.Config{Dir: dir, Retention: 7}, ts.d.DB, q, nil)
	ts.d.BackupSchedule = "daily"
	ts.h, _ = New(ts.d)
	return ts, q, dir
}

func TestBackupsRequireSignIn(t *testing.T) {
	ts, _, _ := backupServer(t)
	for _, c := range []struct{ method, path string }{
		{"GET", "/api/v1/backups"},
		{"POST", "/api/v1/backups"},
		{"GET", "/api/v1/backups/0197a1f0-0000-7000-8000-000000000000/download"},
	} {
		if rec := ts.anon(c.method, c.path, nil); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s without a session = %d, want 401", c.method, c.path, rec.Code)
		}
	}
}

func TestBackupNowQueuesOneJobAndListsIt(t *testing.T) {
	ts, queue, dir := backupServer(t)

	rec := ts.do("GET", "/api/v1/backups", nil)
	list := decode[BackupListBody](t, rec)
	if rec.Code != 200 || len(list.Items) != 0 || list.Directory != dir || list.Schedule != "daily" || list.Retention != 7 {
		t.Fatalf("empty list: %d %+v", rec.Code, list)
	}

	rec = ts.do("POST", "/api/v1/backups", nil)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("back up now = %d %s", rec.Code, rec.Body)
	}
	run := decode[BackupRun](t, rec)
	if run.Status != "queued" || run.Trigger != "manual" || len(queue.queued) != 1 {
		t.Fatalf("run = %+v, queued jobs = %d", run, len(queue.queued))
	}
	if args, ok := queue.queued[0].(backup.Args); !ok || args.ID != run.ID {
		t.Fatalf("queued job = %#v", queue.queued[0])
	}

	// A second click while the first is pending is a conflict, not a second job.
	if rec := ts.do("POST", "/api/v1/backups", nil); rec.Code != http.StatusConflict {
		t.Fatalf("second back up now = %d, want 409", rec.Code)
	}
	if len(queue.queued) != 1 {
		t.Fatalf("queued jobs = %d, want 1", len(queue.queued))
	}
	list = decode[BackupListBody](t, ts.do("GET", "/api/v1/backups", nil))
	if len(list.Items) != 1 || list.Items[0].ID != run.ID {
		t.Fatalf("list = %+v", list)
	}
}

func TestDownloadBackupHasSafeHeaders(t *testing.T) {
	ts, _, dir := backupServer(t)
	ctx := context.Background()
	q := dbq.New(ts.d.DB)
	name := "invoice-studio-20261226T120000Z.tar"
	if err := os.WriteFile(filepath.Join(dir, name), []byte("archive bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	row, err := q.BackupsCreate(ctx, dbq.BackupsCreateParams{Status: "queued", Trigger: "cli"})
	if err != nil {
		t.Fatal(err)
	}
	size := int64(13)
	if err := q.BackupsMarkSucceeded(ctx, dbq.BackupsMarkSucceededParams{ID: row.ID, Filename: &name, SizeBytes: &size}); err != nil {
		t.Fatal(err)
	}

	rec := ts.do("GET", "/api/v1/backups/"+row.ID.String()+"/download", nil)
	h := rec.Header()
	if rec.Code != 200 || rec.Body.String() != "archive bytes" {
		t.Fatalf("download = %d %q", rec.Code, rec.Body)
	}
	for k, want := range map[string]string{
		"Content-Type":           "application/x-tar",
		"Content-Disposition":    `attachment; filename="` + name + `"`,
		"Cache-Control":          "no-store",
		"X-Content-Type-Options": "nosniff",
		"Content-Length":         "13",
	} {
		if h.Get(k) != want {
			t.Errorf("%s = %q, want %q", k, h.Get(k), want)
		}
	}
	var audited int
	_ = ts.d.DB.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action = 'backup.downloaded'`).Scan(&audited)
	if audited != 1 {
		t.Errorf("download audit entries = %d, want 1", audited)
	}

	// Once the file is gone, it is reported as missing and the download is a 404.
	if err := os.Remove(filepath.Join(dir, name)); err != nil {
		t.Fatal(err)
	}
	if rec := ts.do("GET", "/api/v1/backups/"+row.ID.String()+"/download", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("download of a deleted archive = %d, want 404", rec.Code)
	}
	list := decode[BackupListBody](t, ts.do("GET", "/api/v1/backups", nil))
	if list.Items[0].Status != "missing" {
		t.Fatalf("status = %q, want missing", list.Items[0].Status)
	}
	// Unknown ids are 404 too.
	if rec := ts.do("GET", "/api/v1/backups/0197a1f0-0000-7000-8000-000000000000/download", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown id = %d, want 404", rec.Code)
	}
}
