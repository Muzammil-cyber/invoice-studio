-- name: BackupsCreate :one
INSERT INTO backups (status, trigger) VALUES ($1, $2) RETURNING *;

-- name: BackupsGet :one
SELECT * FROM backups WHERE id = $1;

-- name: BackupsList :many
SELECT * FROM backups ORDER BY created_at DESC LIMIT $1;

-- name: BackupsMarkRunning :exec
UPDATE backups SET status = 'running', started_at = now() WHERE id = $1;

-- name: BackupsMarkSucceeded :exec
UPDATE backups
SET status = 'succeeded', finished_at = now(), filename = $2, size_bytes = $3,
    app_version = $4, migration_version = $5, file_count = $6, error = NULL
WHERE id = $1;

-- name: BackupsMarkFailed :exec
UPDATE backups SET status = 'failed', finished_at = now(), error = $2 WHERE id = $1;

-- name: BackupsMarkMissing :exec
UPDATE backups SET status = 'missing' WHERE id = $1 AND status = 'succeeded';

-- name: BackupsFailRunning :execrows
UPDATE backups SET status = 'failed', finished_at = now(), error = $1 WHERE status = 'running';

-- name: BackupsListSucceeded :many
SELECT * FROM backups WHERE status = 'succeeded' ORDER BY created_at DESC;

-- name: BackupsDelete :exec
DELETE FROM backups WHERE id = $1;
