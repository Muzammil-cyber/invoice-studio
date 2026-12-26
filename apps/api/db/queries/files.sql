-- Shared file metadata queries (used by internal/files).

-- name: CreateFile :one
INSERT INTO files (kind, filename, content_type, size_bytes, sha256, storage_key)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING *;

-- name: GetFile :one
SELECT * FROM files WHERE id = $1;

-- name: DeleteFile :exec
DELETE FROM files WHERE id = $1;
