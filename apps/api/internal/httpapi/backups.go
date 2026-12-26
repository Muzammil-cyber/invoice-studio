package httpapi

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humagin"
	"github.com/google/uuid"

	"invoice-studio/api/internal/backup"
	"invoice-studio/api/internal/db/dbq"
)

// BackupRun is one backup attempt.
type BackupRun struct {
	ID               uuid.UUID  `json:"id"`
	Status           string     `json:"status" enum:"queued,running,succeeded,failed,missing" doc:"missing: the archive is no longer in the backup directory"`
	Trigger          string     `json:"trigger" enum:"scheduled,manual,cli"`
	Filename         *string    `json:"filename,omitempty"`
	SizeBytes        *int64     `json:"sizeBytes,omitempty"`
	AppVersion       *string    `json:"appVersion,omitempty"`
	MigrationVersion *int64     `json:"migrationVersion,omitempty"`
	FileCount        *int32     `json:"fileCount,omitempty" doc:"Uploaded files in the archive"`
	Error            *string    `json:"error,omitempty"`
	CreatedAt        time.Time  `json:"createdAt"`
	StartedAt        *time.Time `json:"startedAt,omitempty"`
	FinishedAt       *time.Time `json:"finishedAt,omitempty"`
}

type BackupListBody struct {
	Directory string      `json:"directory" doc:"Where archives are written on the server (BACKUP_DIR)"`
	Schedule  string      `json:"schedule" doc:"BACKUP_SCHEDULE: off, hourly, daily, weekly or a duration"`
	Retention int         `json:"retention" doc:"Successful backups kept (BACKUP_RETENTION); 0 keeps all"`
	Items     []BackupRun `json:"items"`
}

type BackupListOutput struct{ Body BackupListBody }

type BackupRunOutput struct{ Body BackupRun }

type BackupIDInput struct {
	ID uuid.UUID `path:"id" format:"uuid"`
}

func toBackupRun(r dbq.Backup) BackupRun {
	return BackupRun{
		ID: r.ID, Status: r.Status, Trigger: r.Trigger, Filename: r.Filename, SizeBytes: r.SizeBytes,
		AppVersion: r.AppVersion, MigrationVersion: r.MigrationVersion, FileCount: r.FileCount, Error: r.Error,
		CreatedAt: r.CreatedAt, StartedAt: r.StartedAt, FinishedAt: r.FinishedAt,
	}
}

// registerBackups registers: backup history, "Back up now" and archive download.
// Restoring is deliberately not an API: it replaces the whole database, so it
// is a command-line action (invoice-studio restore).
func registerBackups(api huma.API, d Deps) {
	tags := []string{"Backups"}

	huma.Register(api, huma.Operation{
		OperationID: "listBackups",
		Method:      http.MethodGet,
		Path:        "/api/v1/backups",
		Summary:     "List backups",
		Description: "Recent backup runs, newest first, with the backup settings.",
		Tags:        tags,
	}, func(ctx context.Context, _ *struct{}) (*BackupListOutput, error) {
		out := &BackupListOutput{}
		out.Body.Items = []BackupRun{}
		if d.Backups == nil {
			return out, nil
		}
		rows, err := d.Backups.List(ctx, 100)
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			out.Body.Items = append(out.Body.Items, toBackupRun(r))
		}
		out.Body.Directory = d.Backups.Dir()
		out.Body.Schedule = d.BackupSchedule
		out.Body.Retention = d.Backups.Retention()
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "createBackup",
		Method:        http.MethodPost,
		Path:          "/api/v1/backups",
		Summary:       "Back up now",
		Description:   "Queues a backup of the database and uploaded files. It runs in the background: poll the list for the result.",
		Tags:          tags,
		DefaultStatus: http.StatusAccepted,
		Errors:        []int{http.StatusConflict},
	}, func(ctx context.Context, _ *struct{}) (*BackupRunOutput, error) {
		if d.Backups == nil {
			return nil, huma.Error503ServiceUnavailable("Backups are not available on this server.")
		}
		row, err := d.Backups.Request(ctx, backup.TriggerManual)
		if errors.Is(err, backup.ErrBusy) {
			return nil, huma.Error409Conflict("A backup is already in progress. Wait for it to finish, then try again.")
		}
		if err != nil {
			return nil, err
		}
		_ = audit(ctx, d.Queries, "backup.requested", "backup", row.ID, map[string]any{})
		return &BackupRunOutput{Body: toBackupRun(row)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "downloadBackup",
		Method:      http.MethodGet,
		Path:        "/api/v1/backups/{id}/download",
		Summary:     "Download a backup",
		Description: "The backup archive (a tar file). It contains all business data, so treat it like a password.",
		Tags:        tags,
		Responses: map[string]*huma.Response{
			"200": {Description: "The archive", Content: map[string]*huma.MediaType{"application/x-tar": {Schema: &huma.Schema{Type: "string", Format: "binary"}}}},
		},
		Errors: []int{http.StatusNotFound},
	}, func(ctx context.Context, in *BackupIDInput) (*huma.StreamResponse, error) {
		if d.Backups == nil {
			return nil, huma.Error404NotFound("Backup not found.")
		}
		row, path, err := d.Backups.File(ctx, in.ID)
		if err != nil {
			return nil, huma.Error404NotFound("This backup's file is not available. It may have been deleted from the backup directory.")
		}
		f, err := os.Open(path)
		if err != nil {
			return nil, huma.Error404NotFound("This backup's file is not available. It may have been deleted from the backup directory.")
		}
		info, err := f.Stat()
		if err != nil {
			_ = f.Close()
			return nil, err
		}
		_ = audit(ctx, d.Queries, "backup.downloaded", "backup", row.ID, map[string]any{})
		return &huma.StreamResponse{Body: func(hctx huma.Context) {
			defer func() { _ = f.Close() }()
			hctx.SetHeader("Content-Type", "application/x-tar")
			hctx.SetHeader("Content-Disposition", `attachment; filename="`+*row.Filename+`"`)
			hctx.SetHeader("Content-Length", strconv.FormatInt(info.Size(), 10))
			// Backups hold everything: never cache them anywhere.
			hctx.SetHeader("Cache-Control", "no-store")
			hctx.SetHeader("Pragma", "no-cache")
			// The server's write timeout would cut a large download short.
			if gc := humagin.Unwrap(hctx); gc != nil {
				_ = http.NewResponseController(gc.Writer).SetWriteDeadline(time.Time{})
			}
			hctx.SetStatus(http.StatusOK)
			_, _ = io.Copy(hctx.BodyWriter(), f)
		}}, nil
	})
}
