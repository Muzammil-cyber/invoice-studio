-- Housekeeping run by background jobs (internal/platform/jobs).

-- name: JobsDeleteExpiredSessions :execrows
DELETE FROM sessions WHERE expires_at < now();

-- name: JobsDeleteOldIdempotencyKeys :execrows
DELETE FROM idempotency_keys WHERE created_at < $1;
