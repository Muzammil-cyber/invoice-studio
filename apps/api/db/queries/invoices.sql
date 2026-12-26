-- Invoice queries (used by internal/invoicing). Names start with "Invoice" or
-- contain "Invoice" so they never clash with other features' queries.

-- name: CreateInvoice :one
INSERT INTO invoices (
    business_profile_id, client_id, title, currency, issue_date, due_date, reference, notes, footer,
    tax_base, discount_kind, discount_value, template_id,
    subtotal, discount_total, tax_total, charge_total, total, replaces_invoice_id
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9,
    $10, $11, $12, $13,
    $14, $15, $16, $17, $18, $19
)
RETURNING *;

-- name: UpdateInvoiceDraft :one
UPDATE invoices SET
    business_profile_id = $2, client_id = $3, title = $4, currency = $5, issue_date = $6, due_date = $7,
    reference = $8, notes = $9, footer = $10, tax_base = $11, discount_kind = $12, discount_value = $13,
    template_id = $14, subtotal = $15, discount_total = $16, tax_total = $17, charge_total = $18,
    total = $19, updated_at = now()
WHERE id = $1 AND status = 'draft'
RETURNING *;

-- name: GetInvoice :one
SELECT * FROM invoices WHERE id = $1;

-- name: GetInvoiceForUpdate :one
SELECT * FROM invoices WHERE id = $1 FOR UPDATE;

-- name: DeleteInvoiceDraft :execrows
DELETE FROM invoices WHERE id = $1 AND status = 'draft';

-- name: ListInvoiceLineItems :many
SELECT * FROM invoice_line_items WHERE invoice_id = $1 ORDER BY position;

-- name: ListInvoiceTaxes :many
SELECT * FROM invoice_taxes WHERE invoice_id = $1 ORDER BY position;

-- name: ListInvoiceCharges :many
SELECT * FROM invoice_charges WHERE invoice_id = $1 ORDER BY position;

-- name: DeleteInvoiceLineItems :exec
DELETE FROM invoice_line_items WHERE invoice_id = $1;

-- name: DeleteInvoiceTaxes :exec
DELETE FROM invoice_taxes WHERE invoice_id = $1;

-- name: DeleteInvoiceCharges :exec
DELETE FROM invoice_charges WHERE invoice_id = $1;

-- name: CreateInvoiceLineItem :exec
INSERT INTO invoice_line_items (invoice_id, position, description, details, quantity, unit, unit_price, amount, source)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9);

-- name: CreateInvoiceTax :exec
INSERT INTO invoice_taxes (invoice_id, position, name, rate, amount)
VALUES ($1, $2, $3, $4, $5);

-- name: CreateInvoiceCharge :exec
INSERT INTO invoice_charges (invoice_id, position, name, amount, source)
VALUES ($1, $2, $3, $4, $5);

-- name: EnsureInvoiceNumberSequence :exec
INSERT INTO invoice_number_sequences (business_profile_id, period)
VALUES ($1, $2)
ON CONFLICT (business_profile_id, period) DO NOTHING;

-- name: LockInvoiceNumberSequence :one
SELECT next_value FROM invoice_number_sequences
WHERE business_profile_id = $1 AND period = $2
FOR UPDATE;

-- name: AdvanceInvoiceNumberSequence :exec
UPDATE invoice_number_sequences SET next_value = next_value + 1
WHERE business_profile_id = $1 AND period = $2;

-- name: IssueInvoice :one
UPDATE invoices SET
    status = 'issued', number = $2, issue_date = $3, due_date = $4, issued_at = now(),
    business_snapshot = $5, client_snapshot = $6, design_snapshot = $7, updated_at = now()
WHERE id = $1 AND status = 'draft'
RETURNING *;

-- name: VoidInvoice :one
UPDATE invoices SET status = 'void', voided_at = now(), void_reason = $2, updated_at = now()
WHERE id = $1 AND status = 'issued' AND amount_paid = 0
RETURNING *;

-- name: InsertInvoiceAudit :exec
INSERT INTO audit_log (action, entity_type, entity_id, data)
VALUES ($1, 'invoice', $2, $3);

-- name: GetInvoiceIdempotencyKey :one
SELECT * FROM idempotency_keys WHERE scope = $1 AND key = $2;

-- name: SaveInvoiceIdempotencyKey :exec
INSERT INTO idempotency_keys (key, scope, request_hash, status, response)
VALUES ($1, $2, $3, $4, $5);

-- name: GetInvoicePDF :one
-- The newest PDF generated for an invoice since it last changed. Payments and
-- voiding bump invoices.updated_at, which makes older PDFs stale.
SELECT f.* FROM generated_documents g
JOIN files f ON f.id = g.file_id
JOIN invoices i ON i.id = g.invoice_id
WHERE g.invoice_id = $1 AND g.kind = 'pdf' AND g.created_at >= i.updated_at
ORDER BY g.created_at DESC
LIMIT 1;

-- name: CreateInvoiceDocument :exec
INSERT INTO generated_documents (invoice_id, file_id, kind) VALUES ($1, $2, 'pdf');

-- name: ListInvoices :many
-- Filters are optional. status: draft | issued | void | overdue | paid | unpaid.
-- Keyset pagination on (created_at, id), newest first.
SELECT i.id, i.business_profile_id, i.client_id, i.status, i.number, i.title, i.currency,
       i.issue_date, i.due_date, i.total, i.amount_paid, i.created_at,
       COALESCE(i.client_snapshot ->> 'name', c.name)::text AS client_name
FROM invoices i
JOIN clients c ON c.id = i.client_id
WHERE i.archived_at IS NULL
  AND (sqlc.narg('status')::text IS NULL
       OR (sqlc.narg('status') IN ('draft', 'issued', 'void') AND i.status = sqlc.narg('status'))
       OR (sqlc.narg('status') = 'overdue' AND i.status = 'issued' AND i.amount_paid < i.total AND i.due_date < sqlc.arg('today')::date)
       OR (sqlc.narg('status') = 'paid' AND i.status = 'issued' AND i.amount_paid >= i.total)
       OR (sqlc.narg('status') = 'unpaid' AND i.status = 'issued' AND i.amount_paid < i.total))
  AND (sqlc.narg('client_id')::uuid IS NULL OR i.client_id = sqlc.narg('client_id'))
  AND (sqlc.narg('business_profile_id')::uuid IS NULL OR i.business_profile_id = sqlc.narg('business_profile_id'))
  AND (sqlc.narg('issued_from')::date IS NULL OR i.issue_date >= sqlc.narg('issued_from'))
  AND (sqlc.narg('issued_to')::date IS NULL OR i.issue_date <= sqlc.narg('issued_to'))
  AND (sqlc.narg('search')::text IS NULL
       OR i.number ILIKE sqlc.narg('search') ESCAPE '\'
       OR i.title ILIKE sqlc.narg('search') ESCAPE '\'
       OR COALESCE(i.client_snapshot ->> 'name', c.name) ILIKE sqlc.narg('search') ESCAPE '\')
  AND (sqlc.narg('cursor_created_at')::timestamptz IS NULL
       OR (i.created_at, i.id) < (sqlc.narg('cursor_created_at')::timestamptz, sqlc.narg('cursor_id')::uuid))
ORDER BY i.created_at DESC, i.id DESC
LIMIT sqlc.arg('row_limit');

-- name: InvoiceTotalsByCurrency :many
-- Outstanding and overdue amounts per currency for the same filters as ListInvoices.
SELECT i.currency::text AS currency,
       count(*)::bigint AS invoice_count,
       COALESCE(sum(i.total - i.amount_paid) FILTER (WHERE i.status = 'issued'), 0)::numeric(20,4) AS outstanding,
       COALESCE(sum(i.total - i.amount_paid) FILTER (WHERE i.status = 'issued' AND i.due_date < sqlc.arg('today')::date), 0)::numeric(20,4) AS overdue
FROM invoices i
JOIN clients c ON c.id = i.client_id
WHERE i.archived_at IS NULL
  AND (sqlc.narg('status')::text IS NULL
       OR (sqlc.narg('status') IN ('draft', 'issued', 'void') AND i.status = sqlc.narg('status'))
       OR (sqlc.narg('status') = 'overdue' AND i.status = 'issued' AND i.amount_paid < i.total AND i.due_date < sqlc.arg('today')::date)
       OR (sqlc.narg('status') = 'paid' AND i.status = 'issued' AND i.amount_paid >= i.total)
       OR (sqlc.narg('status') = 'unpaid' AND i.status = 'issued' AND i.amount_paid < i.total))
  AND (sqlc.narg('client_id')::uuid IS NULL OR i.client_id = sqlc.narg('client_id'))
  AND (sqlc.narg('business_profile_id')::uuid IS NULL OR i.business_profile_id = sqlc.narg('business_profile_id'))
  AND (sqlc.narg('issued_from')::date IS NULL OR i.issue_date >= sqlc.narg('issued_from'))
  AND (sqlc.narg('issued_to')::date IS NULL OR i.issue_date <= sqlc.narg('issued_to'))
  AND (sqlc.narg('search')::text IS NULL
       OR i.number ILIKE sqlc.narg('search') ESCAPE '\'
       OR i.title ILIKE sqlc.narg('search') ESCAPE '\'
       OR COALESCE(i.client_snapshot ->> 'name', c.name) ILIKE sqlc.narg('search') ESCAPE '\')
GROUP BY i.currency
ORDER BY i.currency;

-- name: InvoiceSummaryByCurrency :many
-- Dashboard figures per currency. month_start/month_end bound the current month.
SELECT i.currency::text AS currency,
       COALESCE(sum(i.total - i.amount_paid) FILTER (WHERE i.status = 'issued'), 0)::numeric(20,4) AS outstanding,
       count(*) FILTER (WHERE i.status = 'issued' AND i.amount_paid < i.total)::bigint AS outstanding_count,
       COALESCE(sum(i.total - i.amount_paid) FILTER (WHERE i.status = 'issued' AND i.due_date < sqlc.arg('today')::date), 0)::numeric(20,4) AS overdue,
       count(*) FILTER (WHERE i.status = 'issued' AND i.amount_paid < i.total AND i.due_date < sqlc.arg('today')::date)::bigint AS overdue_count,
       COALESCE(sum(i.total) FILTER (WHERE i.status = 'issued' AND i.issue_date >= sqlc.arg('month_start')::date AND i.issue_date < sqlc.arg('month_end')::date), 0)::numeric(20,4) AS issued_this_month,
       count(*) FILTER (WHERE i.status = 'issued' AND i.issue_date >= sqlc.arg('month_start')::date AND i.issue_date < sqlc.arg('month_end')::date)::bigint AS issued_this_month_count,
       count(*) FILTER (WHERE i.status = 'draft')::bigint AS draft_count
FROM invoices i
WHERE i.archived_at IS NULL
GROUP BY i.currency
ORDER BY i.currency;

-- name: InvoiceCollectedByCurrency :many
-- Money applied to invoices from payments received in [month_start, month_end).
SELECT i.currency::text AS currency, COALESCE(sum(a.amount), 0)::numeric(20,4) AS collected
FROM payment_allocations a
JOIN payments p ON p.id = a.payment_id
JOIN invoices i ON i.id = a.invoice_id
WHERE p.voided_at IS NULL
  AND p.received_on >= sqlc.arg('month_start')::date AND p.received_on < sqlc.arg('month_end')::date
GROUP BY i.currency
ORDER BY i.currency;

-- name: InvoiceGetDefaultBusinessProfile :one
-- The default profile, or the oldest active one when none is marked default.
SELECT * FROM business_profiles
WHERE archived_at IS NULL
ORDER BY is_default DESC, created_at
LIMIT 1;
