-- Recurring invoice schedules (used by internal/recurring). Names start with "Recurring".

-- name: RecurringCreate :one
INSERT INTO recurring_schedules (
    business_profile_id, client_id, name, frequency, day_of_month, last_day_of_month, start_date,
    next_run_date, end_date, max_runs, currency, title, reference, notes, footer, template_id, tax_base,
    discount_kind, discount_value, payment_terms_days, source_invoice_id, repeat_every,
    project_id, bill_time
) VALUES (
    @business_profile_id, @client_id, @name, @frequency, sqlc.narg('day_of_month'), @last_day_of_month, @start_date,
    @next_run_date, sqlc.narg('end_date'), sqlc.narg('max_runs'), @currency, @title, @reference, @notes, @footer,
    @template_id, @tax_base, sqlc.narg('discount_kind'), sqlc.narg('discount_value'), @payment_terms_days,
    sqlc.narg('source_invoice_id'), @repeat_every, sqlc.narg('project_id'), @bill_time
)
RETURNING *;

-- name: RecurringUpdate :one
UPDATE recurring_schedules SET
    business_profile_id = @business_profile_id, client_id = @client_id, name = @name, frequency = @frequency,
    repeat_every = @repeat_every, bill_time = @bill_time,
    day_of_month = sqlc.narg('day_of_month'), last_day_of_month = @last_day_of_month, start_date = @start_date,
    next_run_date = sqlc.narg('next_run_date'), end_date = sqlc.narg('end_date'), max_runs = sqlc.narg('max_runs'),
    status = @status, currency = @currency, title = @title, reference = @reference, notes = @notes, footer = @footer,
    template_id = @template_id, tax_base = @tax_base, discount_kind = sqlc.narg('discount_kind'),
    discount_value = sqlc.narg('discount_value'), payment_terms_days = @payment_terms_days, last_error = '',
    updated_at = now()
WHERE id = @id
RETURNING *;

-- name: RecurringGet :one
SELECT * FROM recurring_schedules WHERE id = $1;

-- name: RecurringGetForUpdate :one
SELECT * FROM recurring_schedules WHERE id = $1 FOR UPDATE;

-- name: RecurringList :many
SELECT s.*, c.name AS client_name
FROM recurring_schedules s
JOIN clients c ON c.id = s.client_id
WHERE (sqlc.narg('client_id')::uuid IS NULL OR s.client_id = sqlc.narg('client_id')::uuid)
ORDER BY s.status = 'ended', s.next_run_date NULLS LAST, lower(s.name), s.id;

-- name: RecurringSetState :one
UPDATE recurring_schedules SET
    status = @status, next_run_date = sqlc.narg('next_run_date'), runs_created = @runs_created,
    last_error = @last_error, updated_at = now()
WHERE id = @id
RETURNING *;

-- name: RecurringSetError :exec
UPDATE recurring_schedules SET last_error = @last_error, updated_at = now() WHERE id = @id;

-- name: RecurringDeleteLines :exec
DELETE FROM recurring_schedule_lines WHERE schedule_id = $1;

-- name: RecurringDeleteTaxes :exec
DELETE FROM recurring_schedule_taxes WHERE schedule_id = $1;

-- name: RecurringDeleteCharges :exec
DELETE FROM recurring_schedule_charges WHERE schedule_id = $1;

-- name: RecurringCreateLine :exec
INSERT INTO recurring_schedule_lines (schedule_id, position, description, details, quantity, unit, unit_price)
VALUES ($1, $2, $3, $4, $5, $6, $7);

-- name: RecurringCreateTax :exec
INSERT INTO recurring_schedule_taxes (schedule_id, position, name, rate) VALUES ($1, $2, $3, $4);

-- name: RecurringCreateCharge :exec
INSERT INTO recurring_schedule_charges (schedule_id, position, name, amount) VALUES ($1, $2, $3, $4);

-- name: RecurringListLines :many
SELECT * FROM recurring_schedule_lines WHERE schedule_id = $1 ORDER BY position;

-- name: RecurringListTaxes :many
SELECT * FROM recurring_schedule_taxes WHERE schedule_id = $1 ORDER BY position;

-- name: RecurringListCharges :many
SELECT * FROM recurring_schedule_charges WHERE schedule_id = $1 ORDER BY position;

-- The next active schedule that is due, locked for this transaction. Rows locked
-- by a concurrent run are skipped (that run is handling them), and skip lists
-- schedules this run already tried and could not make a draft for.
-- name: RecurringLockNextDue :one
SELECT * FROM recurring_schedules
WHERE status = 'active' AND next_run_date <= @today::date
  AND NOT (id = ANY(@skip::uuid[]))
ORDER BY next_run_date, id
LIMIT 1
FOR UPDATE SKIP LOCKED;

-- Records that a period has been handled. Returns no row when it already was.
-- name: RecurringInsertRun :one
INSERT INTO recurring_runs (schedule_id, run_date, period_start, period_end)
VALUES (@schedule_id, @run_date, @period_start, @period_end)
ON CONFLICT (schedule_id, period_start) DO NOTHING
RETURNING *;

-- name: RecurringSetRunInvoice :exec
UPDATE recurring_runs SET invoice_id = @invoice_id WHERE id = @id;

-- name: RecurringListRuns :many
SELECT r.*, i.status AS invoice_status, i.number AS invoice_number
FROM recurring_runs r
LEFT JOIN invoices i ON i.id = r.invoice_id
WHERE r.schedule_id = $1
ORDER BY r.period_start DESC
LIMIT 50;

-- Drafts made by schedules that are still drafts: the "ready to review" list.
-- name: RecurringDraftsToReview :many
SELECT r.id AS run_id, r.schedule_id, r.run_date, r.period_start, r.period_end, r.created_at,
       s.name AS schedule_name, i.id AS invoice_id, i.currency, i.total, i.issue_date, c.name AS client_name
FROM recurring_runs r
JOIN recurring_schedules s ON s.id = r.schedule_id
JOIN invoices i ON i.id = r.invoice_id
JOIN clients c ON c.id = i.client_id
WHERE i.status = 'draft'
ORDER BY r.run_date DESC, r.created_at DESC, r.id
LIMIT 100;

-- name: RecurringInsertAudit :exec
INSERT INTO audit_log (action, entity_type, entity_id, data) VALUES ($1, $2, $3, $4);

-- A period with nothing to bill leaves no run behind.
-- name: RecurringDeleteRun :exec
DELETE FROM recurring_runs WHERE id = $1;

-- name: RecurringLastRunDate :one
SELECT run_date FROM recurring_runs WHERE schedule_id = $1 ORDER BY run_date DESC LIMIT 1;
