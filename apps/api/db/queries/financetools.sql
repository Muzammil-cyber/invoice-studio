-- Read-only queries behind the finance Q&A tools (internal/financetools).
-- Amounts are summed per currency and never added across currencies.

-- name: FinanceToolOutstanding :many
SELECT i.currency::text AS currency,
       COALESCE(sum(i.total - i.amount_paid), 0)::numeric(20,4) AS outstanding,
       count(*)::bigint AS invoice_count,
       COALESCE(sum(i.total - i.amount_paid) FILTER (WHERE i.due_date < sqlc.arg('as_of')::date), 0)::numeric(20,4) AS overdue,
       count(*) FILTER (WHERE i.due_date < sqlc.arg('as_of')::date)::bigint AS overdue_count
FROM invoices i
WHERE i.archived_at IS NULL AND i.status = 'issued' AND i.amount_paid < i.total
  AND (sqlc.narg('currency')::text IS NULL OR i.currency = sqlc.narg('currency')::text)
GROUP BY i.currency
ORDER BY i.currency;

-- name: FinanceToolPaymentsReceived :many
SELECT p.currency::text AS currency,
       COALESCE(sum(p.amount), 0)::numeric(20,4) AS received,
       count(*)::bigint AS payment_count,
       COALESCE(sum(a.allocated), 0)::numeric(20,4) AS applied
FROM payments p
LEFT JOIN (SELECT payment_id, sum(amount) AS allocated FROM payment_allocations GROUP BY payment_id) a ON a.payment_id = p.id
WHERE p.voided_at IS NULL
  AND p.received_on >= sqlc.arg('from_date')::date AND p.received_on <= sqlc.arg('to_date')::date
  AND (sqlc.narg('currency')::text IS NULL OR p.currency = sqlc.narg('currency')::text)
GROUP BY p.currency
ORDER BY p.currency;

-- name: FinanceToolInvoiced :many
SELECT i.currency::text AS currency,
       COALESCE(sum(i.total), 0)::numeric(20,4) AS invoiced,
       count(*)::bigint AS invoice_count,
       COALESCE(sum(i.amount_paid), 0)::numeric(20,4) AS paid
FROM invoices i
WHERE i.archived_at IS NULL AND i.status = 'issued'
  AND i.issue_date >= sqlc.arg('from_date')::date AND i.issue_date <= sqlc.arg('to_date')::date
  AND (sqlc.narg('currency')::text IS NULL OR i.currency = sqlc.narg('currency')::text)
GROUP BY i.currency
ORDER BY i.currency;

-- name: FinanceToolTopClientsInvoiced :many
SELECT c.id AS client_id, c.name AS client_name,
       COALESCE(sum(i.total), 0)::numeric(20,4) AS amount,
       count(*)::bigint AS item_count
FROM invoices i
JOIN clients c ON c.id = i.client_id
WHERE i.archived_at IS NULL AND i.status = 'issued' AND i.currency = sqlc.arg('currency')::text
  AND i.issue_date >= sqlc.arg('from_date')::date AND i.issue_date <= sqlc.arg('to_date')::date
GROUP BY c.id, c.name
ORDER BY amount DESC, c.name
LIMIT sqlc.arg('row_limit');

-- name: FinanceToolTopClientsPaid :many
SELECT c.id AS client_id, c.name AS client_name,
       COALESCE(sum(p.amount), 0)::numeric(20,4) AS amount,
       count(*)::bigint AS item_count
FROM payments p
JOIN clients c ON c.id = p.client_id
WHERE p.voided_at IS NULL AND p.currency = sqlc.arg('currency')::text
  AND p.received_on >= sqlc.arg('from_date')::date AND p.received_on <= sqlc.arg('to_date')::date
GROUP BY c.id, c.name
ORDER BY amount DESC, c.name
LIMIT sqlc.arg('row_limit');

-- name: FinanceToolFindInvoices :many
-- status: draft | issued | void | unpaid | overdue | paid, or NULL for any.
SELECT i.id, i.number, i.status, i.currency::text AS currency, i.issue_date, i.due_date,
       i.total, i.amount_paid, i.title, c.id AS client_id, c.name AS client_name
FROM invoices i
JOIN clients c ON c.id = i.client_id
WHERE i.archived_at IS NULL
  AND (sqlc.narg('status')::text IS NULL
       OR (sqlc.narg('status')::text IN ('draft', 'issued', 'void') AND i.status = sqlc.narg('status')::text)
       OR (sqlc.narg('status')::text = 'unpaid' AND i.status = 'issued' AND i.amount_paid < i.total)
       OR (sqlc.narg('status')::text = 'overdue' AND i.status = 'issued' AND i.amount_paid < i.total AND i.due_date < sqlc.arg('today')::date)
       OR (sqlc.narg('status')::text = 'paid' AND i.status = 'issued' AND i.amount_paid >= i.total))
  AND (sqlc.narg('client_id')::uuid IS NULL OR i.client_id = sqlc.narg('client_id')::uuid)
  AND (sqlc.narg('number')::text IS NULL OR lower(i.number) = lower(sqlc.narg('number')::text))
  AND (sqlc.narg('currency')::text IS NULL OR i.currency = sqlc.narg('currency')::text)
  AND (sqlc.narg('from_date')::date IS NULL OR i.issue_date >= sqlc.narg('from_date')::date)
  AND (sqlc.narg('to_date')::date IS NULL OR i.issue_date <= sqlc.narg('to_date')::date)
ORDER BY i.issue_date DESC NULLS LAST, i.created_at DESC
LIMIT sqlc.arg('row_limit');

-- name: FinanceToolFindPayments :many
SELECT p.id, p.currency::text AS currency, p.amount, p.received_on, p.method, p.reference,
       c.id AS client_id, c.name AS client_name,
       COALESCE((SELECT sum(a.amount) FROM payment_allocations a WHERE a.payment_id = p.id), 0)::numeric(20,4) AS applied
FROM payments p
JOIN clients c ON c.id = p.client_id
WHERE p.voided_at IS NULL
  AND (sqlc.narg('client_id')::uuid IS NULL OR p.client_id = sqlc.narg('client_id')::uuid)
  AND (sqlc.narg('currency')::text IS NULL OR p.currency = sqlc.narg('currency')::text)
  AND (sqlc.narg('from_date')::date IS NULL OR p.received_on >= sqlc.narg('from_date')::date)
  AND (sqlc.narg('to_date')::date IS NULL OR p.received_on <= sqlc.narg('to_date')::date)
ORDER BY p.received_on DESC, p.created_at DESC
LIMIT sqlc.arg('row_limit');

-- name: FinanceToolListClients :many
SELECT id, name FROM clients WHERE archived_at IS NULL ORDER BY lower(name);
