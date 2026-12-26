-- name: CreateTemplate :one
INSERT INTO templates (name, based_on) VALUES ($1, $2) RETURNING *;

-- name: InsertTemplateVersion :exec
INSERT INTO template_versions (template_id, version, spec, source, restored_from) VALUES ($1, $2, $3, $4, $5);

-- name: GetTemplateForUpdate :one
SELECT * FROM templates WHERE id = $1 FOR UPDATE;

-- name: BumpTemplateVersion :one
UPDATE templates SET current_version = current_version + 1, name = $2, updated_at = now()
WHERE id = $1 RETURNING *;

-- name: GetTemplateCurrent :one
-- The template with its current spec; archived ones too, so drafts using them still render.
SELECT t.*, v.spec
FROM templates t
JOIN template_versions v ON v.template_id = t.id AND v.version = t.current_version
WHERE t.id = $1;

-- name: ListTemplatesCurrent :many
SELECT t.*, v.spec
FROM templates t
JOIN template_versions v ON v.template_id = t.id AND v.version = t.current_version
WHERE t.archived_at IS NULL
ORDER BY lower(t.name), t.id;

-- name: ArchiveTemplate :execrows
UPDATE templates SET archived_at = coalesce(archived_at, now()), updated_at = now() WHERE id = $1;

-- name: ListTemplateVersions :many
-- Newest first. Pass before = 0 for the first page.
SELECT version, source, restored_from, created_at
FROM template_versions
WHERE template_id = sqlc.arg(template_id)
  AND (sqlc.arg(before)::integer = 0 OR version < sqlc.arg(before)::integer)
ORDER BY version DESC
LIMIT sqlc.arg(page_size);

-- name: GetTemplateVersion :one
SELECT * FROM template_versions WHERE template_id = $1 AND version = $2;
