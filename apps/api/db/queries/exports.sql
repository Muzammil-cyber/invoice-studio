-- Full data export runs (used by internal/export). Names start with "Export".

-- name: ExportCreate :one
INSERT INTO data_exports (status) VALUES ('queued') RETURNING *;

-- name: ExportGet :one
SELECT * FROM data_exports WHERE id = $1;

-- name: ExportList :many
SELECT * FROM data_exports ORDER BY created_at DESC, id DESC LIMIT $1;

-- name: ExportListSucceeded :many
SELECT * FROM data_exports WHERE status = 'succeeded' ORDER BY created_at DESC, id DESC;

-- name: ExportMarkRunning :exec
UPDATE data_exports SET status = 'running', started_at = now() WHERE id = $1;

-- name: ExportMarkSucceeded :exec
UPDATE data_exports SET status = 'succeeded', filename = @filename, size_bytes = @size_bytes,
    table_count = @table_count, row_count = @row_count, file_count = @file_count, finished_at = now()
WHERE id = @id;

-- name: ExportMarkFailed :exec
UPDATE data_exports SET status = 'failed', error = @error, finished_at = now() WHERE id = @id;

-- name: ExportMarkMissing :exec
UPDATE data_exports SET status = 'missing' WHERE id = $1;

-- name: ExportFailRunning :execrows
UPDATE data_exports SET status = 'failed', error = @error, finished_at = now()
WHERE status = 'running';

-- name: ExportDelete :exec
DELETE FROM data_exports WHERE id = $1;

-- name: ExportInsertAudit :exec
INSERT INTO audit_log (action, entity_type, entity_id, data) VALUES ($1, $2, $3, $4);
