-- name: AIListFeatureSettings :many
SELECT * FROM ai_feature_settings ORDER BY feature;

-- name: AIGetFeatureSetting :one
SELECT * FROM ai_feature_settings WHERE feature = $1;

-- name: AIUpsertFeatureSetting :one
INSERT INTO ai_feature_settings (feature, enabled, context, updated_at)
VALUES ($1, $2, $3, now())
ON CONFLICT (feature) DO UPDATE
SET enabled = EXCLUDED.enabled, context = EXCLUDED.context, updated_at = now()
RETURNING *;

-- name: AIInsertGeneration :one
INSERT INTO ai_generations (feature, provider, model, request, response, outcome, error, input_tokens, output_tokens, duration_ms)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
RETURNING id, created_at;

-- name: AIListGenerations :many
-- Newest first; the cursor is the (created_at, id) of the last row seen.
SELECT * FROM ai_generations
WHERE sqlc.narg('cursor_created_at')::timestamptz IS NULL
   OR (created_at, id) < (sqlc.narg('cursor_created_at')::timestamptz, sqlc.narg('cursor_id')::uuid)
ORDER BY created_at DESC, id DESC
LIMIT sqlc.arg('row_limit');

-- name: AIGetGeneration :one
SELECT * FROM ai_generations WHERE id = $1;
