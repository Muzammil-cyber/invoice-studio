-- name: CreateTemplate :one
INSERT INTO templates (name, based_on) VALUES ($1, $2) RETURNING *;

-- name: InsertTemplateVersion :exec
INSERT INTO template_versions (template_id, version, spec) VALUES ($1, $2, $3);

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
