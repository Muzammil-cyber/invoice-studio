-- Estimate (quote) queries (used by internal/work). Names start with "Estimate".

-- name: EstimateCreate :one
INSERT INTO estimates (
    business_profile_id, client_id, project_id, number, title, currency, issue_date, valid_until,
    reference, notes, footer, tax_base, discount_kind, discount_value, template_id,
    subtotal, discount_total, tax_total, charge_total, total
) VALUES (
    @business_profile_id, @client_id, sqlc.narg('project_id'), @number, @title, @currency, @issue_date, @valid_until,
    @reference, @notes, @footer, @tax_base, sqlc.narg('discount_kind'), sqlc.narg('discount_value'), @template_id,
    @subtotal, @discount_total, @tax_total, @charge_total, @total
)
RETURNING *;

-- name: EstimateUpdate :one
UPDATE estimates SET
    client_id = @client_id, project_id = sqlc.narg('project_id'), title = @title, currency = @currency,
    issue_date = @issue_date, valid_until = @valid_until, reference = @reference, notes = @notes, footer = @footer,
    tax_base = @tax_base, discount_kind = sqlc.narg('discount_kind'), discount_value = sqlc.narg('discount_value'),
    template_id = @template_id, subtotal = @subtotal, discount_total = @discount_total, tax_total = @tax_total,
    charge_total = @charge_total, total = @total, updated_at = now()
WHERE id = @id
RETURNING *;

-- name: EstimateGet :one
SELECT * FROM estimates WHERE id = $1;

-- name: EstimateGetForUpdate :one
SELECT * FROM estimates WHERE id = $1 FOR UPDATE;

-- name: EstimateSetStatus :one
UPDATE estimates SET
    status = @status,
    sent_at = CASE WHEN @status::text = 'sent' THEN coalesce(sent_at, now()) ELSE sent_at END,
    decided_at = CASE WHEN @status::text IN ('accepted', 'declined', 'expired') THEN now() ELSE NULL END,
    updated_at = now()
WHERE id = @id
RETURNING *;

-- name: EstimateSetConverted :one
UPDATE estimates SET converted_invoice_id = @invoice_id, converted_at = now(), updated_at = now()
WHERE id = @id
RETURNING *;

-- name: EstimateSetArchived :one
UPDATE estimates
SET archived_at = CASE WHEN @archived::boolean THEN coalesce(archived_at, now()) ELSE NULL END, updated_at = now()
WHERE id = @id
RETURNING *;

-- EstimateList pages by (created_at, id), newest first. status 'expired' also
-- matches sent estimates past their valid-until date.
-- name: EstimateList :many
SELECT e.*, c.name AS client_name, p.name AS project_name
FROM estimates e
JOIN clients c ON c.id = e.client_id
LEFT JOIN projects p ON p.id = e.project_id
WHERE (CASE WHEN @include_archived::boolean THEN true ELSE e.archived_at IS NULL END)
  AND (sqlc.narg('client_id')::uuid IS NULL OR e.client_id = sqlc.narg('client_id')::uuid)
  AND (sqlc.narg('project_id')::uuid IS NULL OR e.project_id = sqlc.narg('project_id')::uuid)
  AND (CASE @status::text
           WHEN '' THEN true
           WHEN 'expired' THEN e.status = 'expired' OR (e.status = 'sent' AND e.valid_until < @today::date)
           WHEN 'sent' THEN e.status = 'sent' AND e.valid_until >= @today::date
           ELSE e.status = @status::text
       END)
  AND (@q::text = '' OR e.number ILIKE @q::text OR e.title ILIKE @q::text OR c.name ILIKE @q::text)
  AND (NOT @has_cursor::boolean OR (e.created_at, e.id) < (@after_at::timestamptz, @after_id::uuid))
ORDER BY e.created_at DESC, e.id DESC
LIMIT @lim;

-- name: EstimateByInvoice :one
SELECT id, number FROM estimates WHERE converted_invoice_id = $1 ORDER BY converted_at DESC LIMIT 1;

-- name: EstimateLineItems :many
SELECT * FROM estimate_line_items WHERE estimate_id = $1 ORDER BY position;

-- name: EstimateTaxes :many
SELECT * FROM estimate_taxes WHERE estimate_id = $1 ORDER BY position;

-- name: EstimateCharges :many
SELECT * FROM estimate_charges WHERE estimate_id = $1 ORDER BY position;

-- name: EstimateDeleteLineItems :exec
DELETE FROM estimate_line_items WHERE estimate_id = $1;

-- name: EstimateDeleteTaxes :exec
DELETE FROM estimate_taxes WHERE estimate_id = $1;

-- name: EstimateDeleteCharges :exec
DELETE FROM estimate_charges WHERE estimate_id = $1;

-- name: EstimateCreateLineItem :exec
INSERT INTO estimate_line_items (estimate_id, position, description, details, quantity, unit, unit_price, amount)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8);

-- name: EstimateCreateTax :exec
INSERT INTO estimate_taxes (estimate_id, position, name, rate, amount) VALUES ($1, $2, $3, $4, $5);

-- name: EstimateCreateCharge :exec
INSERT INTO estimate_charges (estimate_id, position, name, amount) VALUES ($1, $2, $3, $4);

-- name: EstimateEnsureSequence :exec
INSERT INTO estimate_number_sequences (business_profile_id, period) VALUES ($1, $2)
ON CONFLICT (business_profile_id, period) DO NOTHING;

-- name: EstimateLockSequence :one
SELECT next_value FROM estimate_number_sequences WHERE business_profile_id = $1 AND period = $2 FOR UPDATE;

-- name: EstimateAdvanceSequence :exec
UPDATE estimate_number_sequences SET next_value = next_value + 1 WHERE business_profile_id = $1 AND period = $2;

-- name: EstimateNumberTaken :one
SELECT EXISTS (SELECT 1 FROM estimates WHERE business_profile_id = $1 AND number = $2)::boolean;

-- name: EstimateDeleteDraft :one
-- Deletes an estimate only while it is a draft that was never sent or converted;
-- its lines, taxes and charges go with it.
DELETE FROM estimates
WHERE id = @id AND status = 'draft' AND sent_at IS NULL AND converted_invoice_id IS NULL
RETURNING number;

-- The next estimate sequence value for a profile and period, without allocating it.
-- name: EstimatePeekSequence :one
SELECT COALESCE(
    (SELECT next_value FROM estimate_number_sequences
     WHERE business_profile_id = $1 AND period = $2),
    1
)::bigint AS next_value;
