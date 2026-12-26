-- Exchange-rate snapshots and finance settings (used by internal/fx).

-- A provider's snapshot for a day is kept as first fetched.
-- name: FxInsertProviderRate :execrows
INSERT INTO exchange_rates (base, quote, rate, rate_date, source)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (base, quote, rate_date, source) WHERE source <> 'manual' DO NOTHING;

-- Every manual entry is kept; the newest for a pair and day wins.
-- name: FxInsertManualRate :one
INSERT INTO exchange_rates (base, quote, rate, rate_date, source)
VALUES ($1, $2, $3, $4, 'manual')
RETURNING *;

-- Snapshots that can price base→quote on or before a date: the pair itself, its
-- inverse, and both legs against the pivot, newest first.
-- name: FxCandidateRates :many
SELECT * FROM exchange_rates
WHERE rate_date <= @on_date::date AND rate_date >= @not_before::date
  AND ((base = @base AND quote = @quote)
    OR (base = @quote AND quote = @base)
    OR (base = @pivot AND quote IN (@base, @quote))
    OR (quote = @pivot AND base IN (@base, @quote)))
ORDER BY rate_date DESC, fetched_at DESC;

-- Newest first. The cursor is the last row's (rate_date, fetched_at, id).
-- name: FxListRates :many
SELECT * FROM exchange_rates
WHERE (sqlc.narg(base)::text IS NULL OR base = sqlc.narg(base) OR quote = sqlc.narg(base))
  AND (sqlc.narg(quote)::text IS NULL OR quote = sqlc.narg(quote) OR base = sqlc.narg(quote))
  AND (sqlc.narg(source)::text IS NULL OR source = sqlc.narg(source))
  AND (sqlc.narg(cursor_date)::date IS NULL
       OR (rate_date, fetched_at, id) < (sqlc.narg(cursor_date)::date, sqlc.narg(cursor_at)::timestamptz, sqlc.narg(cursor_id)::uuid))
ORDER BY rate_date DESC, fetched_at DESC, id DESC
LIMIT @row_limit;

-- name: FxGetSetting :one
SELECT value FROM app_settings WHERE key = $1;

-- name: FxPutSetting :exec
INSERT INTO app_settings (key, value) VALUES ($1, $2)
ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = now();

-- name: FxDefaultProfileCurrency :one
SELECT default_currency FROM business_profiles
WHERE archived_at IS NULL
ORDER BY is_default DESC, created_at
LIMIT 1;

-- name: FxAddAudit :exec
INSERT INTO audit_log (action, entity_type, entity_id, data)
VALUES ($1, $2, $3, $4);
