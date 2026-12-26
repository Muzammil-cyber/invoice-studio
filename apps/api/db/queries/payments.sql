-- Payments, allocations to invoices, and client credit (used by internal/payments).
-- Credit is never stored: it is always a payment's amount minus its allocations.

-- name: PaymentClient :one
SELECT id, name FROM clients WHERE id = $1;

-- name: CreatePayment :one
INSERT INTO payments (client_id, currency, amount, received_on, method, reference, notes)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING *;

-- name: LockPayment :one
SELECT * FROM payments WHERE id = $1 FOR UPDATE;

-- name: UpdatePayment :one
UPDATE payments
SET currency = $2, amount = $3, received_on = $4, method = $5, reference = $6, notes = $7, updated_at = now()
WHERE id = $1
RETURNING *;

-- name: VoidPayment :one
UPDATE payments SET voided_at = now(), void_reason = $2, updated_at = now()
WHERE id = $1
RETURNING *;

-- Open payments of a client in one currency, oldest first (the order credit is
-- drawn in), locked for the rest of the transaction.
-- name: LockClientPayments :many
SELECT * FROM payments
WHERE client_id = $1 AND currency = $2 AND voided_at IS NULL
ORDER BY received_on, created_at, id
FOR UPDATE;

-- name: PaymentAllocatedTotals :many
SELECT payment_id, coalesce(sum(amount), 0)::numeric(20,4) AS allocated
FROM payment_allocations
WHERE payment_id = ANY(@payment_ids::uuid[])
GROUP BY payment_id;

-- Invoices locked in id order, so concurrent transactions never deadlock.
-- name: LockInvoices :many
SELECT id, client_id, status, number, currency, total, amount_paid, due_date
FROM invoices
WHERE id = ANY(@ids::uuid[])
ORDER BY id
FOR UPDATE;

-- name: GetPaymentInvoice :one
SELECT id, client_id, status, number, currency, total, amount_paid, due_date
FROM invoices WHERE id = $1;

-- name: CreateAllocation :one
INSERT INTO payment_allocations (payment_id, invoice_id, amount)
VALUES ($1, $2, $3)
RETURNING *;

-- name: GetAllocation :one
SELECT * FROM payment_allocations WHERE id = $1 AND payment_id = $2;

-- name: DeleteAllocation :exec
DELETE FROM payment_allocations WHERE id = $1;

-- Keeps invoices.amount_paid equal to the allocations of payments not voided.
-- name: RecomputeInvoicePaid :exec
UPDATE invoices
SET amount_paid = (
        SELECT coalesce(sum(a.amount), 0)
        FROM payment_allocations a
        JOIN payments p ON p.id = a.payment_id
        WHERE a.invoice_id = invoices.id AND p.voided_at IS NULL
    ),
    updated_at = now()
WHERE id = ANY(@ids::uuid[]);

-- name: GetPaymentRow :one
SELECT p.*, c.name AS client_name,
       coalesce((SELECT sum(a.amount) FROM payment_allocations a WHERE a.payment_id = p.id), 0)::numeric(20,4) AS allocated
FROM payments p
JOIN clients c ON c.id = p.client_id
WHERE p.id = $1;

-- Newest first. The cursor is the last row's (received_on, created_at, id).
-- name: ListPayments :many
SELECT p.*, c.name AS client_name,
       coalesce((SELECT sum(a.amount) FROM payment_allocations a WHERE a.payment_id = p.id), 0)::numeric(20,4) AS allocated
FROM payments p
JOIN clients c ON c.id = p.client_id
WHERE (sqlc.narg(client_id)::uuid IS NULL OR p.client_id = sqlc.narg(client_id))
  AND (sqlc.narg(currency)::text IS NULL OR p.currency = sqlc.narg(currency))
  AND (sqlc.narg(received_from)::date IS NULL OR p.received_on >= sqlc.narg(received_from))
  AND (sqlc.narg(received_to)::date IS NULL OR p.received_on <= sqlc.narg(received_to))
  AND (@include_voided::boolean OR p.voided_at IS NULL)
  AND (sqlc.narg(cursor_on)::date IS NULL
       OR (p.received_on, p.created_at, p.id) < (sqlc.narg(cursor_on)::date, sqlc.narg(cursor_at)::timestamptz, sqlc.narg(cursor_id)::uuid))
ORDER BY p.received_on DESC, p.created_at DESC, p.id DESC
LIMIT @row_limit;

-- name: ListPaymentAllocations :many
SELECT a.*, i.number AS invoice_number, i.status AS invoice_status
FROM payment_allocations a
JOIN invoices i ON i.id = a.invoice_id
WHERE a.payment_id = $1
ORDER BY a.created_at, a.id;

-- Allocations of payments that are not voided, applied to one invoice.
-- name: ListInvoiceAllocations :many
SELECT a.id, a.payment_id, a.amount, a.created_at, p.received_on, p.method, p.reference
FROM payment_allocations a
JOIN payments p ON p.id = a.payment_id
WHERE a.invoice_id = $1 AND p.voided_at IS NULL
ORDER BY p.received_on, a.created_at, a.id;

-- Payments with credit left, oldest first.
-- name: ListClientCreditPayments :many
SELECT p.id, p.currency, p.amount, p.received_on, p.method, p.reference,
       (p.amount - coalesce((SELECT sum(a.amount) FROM payment_allocations a WHERE a.payment_id = p.id), 0))::numeric(20,4) AS unallocated
FROM payments p
WHERE p.client_id = $1 AND p.voided_at IS NULL
  AND p.amount > coalesce((SELECT sum(a.amount) FROM payment_allocations a WHERE a.payment_id = p.id), 0)
ORDER BY p.currency, p.received_on, p.created_at, p.id;

-- name: ClientCredit :one
SELECT coalesce((SELECT credit FROM client_credits WHERE client_id = $1 AND currency = $2), 0)::numeric(20,4) AS credit;

-- Issued invoices with something left to pay.
-- name: ListOpenInvoices :many
SELECT i.id, i.client_id, c.name AS client_name, i.number, i.currency, i.total, i.amount_paid, i.due_date, i.issue_date
FROM invoices i
JOIN clients c ON c.id = i.client_id
WHERE i.status = 'issued' AND i.amount_paid < i.total
  AND (sqlc.narg(client_id)::uuid IS NULL OR i.client_id = sqlc.narg(client_id))
  AND (sqlc.narg(currency)::text IS NULL OR i.currency = sqlc.narg(currency))
ORDER BY i.due_date NULLS LAST, i.issue_date, i.number
LIMIT 500;

-- name: GetIdempotencyKey :one
SELECT * FROM idempotency_keys WHERE scope = $1 AND key = $2;

-- name: SaveIdempotencyKey :exec
INSERT INTO idempotency_keys (key, scope, request_hash, status, response)
VALUES ($1, $2, $3, $4, $5);

-- name: AddPaymentAudit :exec
INSERT INTO audit_log (action, entity_type, entity_id, data)
VALUES ($1, $2, $3, $4);
