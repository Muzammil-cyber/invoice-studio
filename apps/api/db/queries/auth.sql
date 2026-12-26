-- Shared auth queries (used by internal/platform/auth). Auth endpoints may add more
-- in db/queries/auth_*.sql.

-- name: OwnerExists :one
SELECT EXISTS (SELECT 1 FROM owner);

-- name: CreateOwner :one
INSERT INTO owner (email, name, password_hash)
VALUES ($1, $2, $3)
RETURNING *;

-- name: GetOwner :one
SELECT * FROM owner LIMIT 1;

-- name: GetOwnerByEmail :one
SELECT * FROM owner WHERE email = $1;

-- name: UpdateOwnerPassword :exec
UPDATE owner SET password_hash = $2, updated_at = now() WHERE id = $1;

-- name: CreateSession :exec
INSERT INTO sessions (token_hash, owner_id, user_agent, ip, expires_at)
VALUES ($1, $2, $3, $4, $5);

-- name: GetSession :one
SELECT s.token_hash, s.expires_at, s.last_seen_at, o.id AS owner_id, o.email, o.name
FROM sessions s
JOIN owner o ON o.id = s.owner_id
WHERE s.token_hash = $1 AND s.expires_at > now();

-- name: TouchSession :exec
UPDATE sessions SET last_seen_at = now(), expires_at = $2 WHERE token_hash = $1;

-- name: DeleteSession :exec
DELETE FROM sessions WHERE token_hash = $1;

-- name: DeleteOwnerSessionsExcept :exec
DELETE FROM sessions WHERE owner_id = $1 AND token_hash <> $2;

-- name: DeleteExpiredSessions :exec
DELETE FROM sessions WHERE expires_at <= now();

-- name: InsertAudit :exec
INSERT INTO audit_log (action, entity_type, entity_id, data)
VALUES ($1, $2, $3, $4);

-- name: DeleteOwnerSessions :exec
DELETE FROM sessions WHERE owner_id = $1;
