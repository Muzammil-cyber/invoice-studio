-- Accounts, transactions, transfers, conversions and payment settlements
-- (used by internal/finance). Balances are never stored: they are the opening
-- balance plus the transactions that are not voided.

-- ── Accounts ───────────────────────────────────────────────────────────────

-- name: FinanceCreateAccount :one
INSERT INTO financial_accounts (name, kind, currency, institution, opening_balance, opening_date, notes, payment_details)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING *;

-- name: FinanceGetAccount :one
SELECT a.*,
       coalesce((SELECT sum(t.amount) FROM transactions t WHERE t.account_id = a.id AND t.voided_at IS NULL), 0)::numeric(20,4) AS transactions_total,
       (SELECT count(*) FROM transactions t WHERE t.account_id = a.id AND t.voided_at IS NULL)::int AS transaction_count
FROM financial_accounts a
WHERE a.id = $1;

-- Shares the account row so it can't change (currency, opening date, archive)
-- while a transaction is added to it.
-- name: FinanceShareAccount :one
SELECT * FROM financial_accounts WHERE id = $1 FOR SHARE;

-- name: FinanceLockAccount :one
SELECT * FROM financial_accounts WHERE id = $1 FOR UPDATE;

-- By name. The cursor is the last row's (lower(name), id).
-- name: FinanceListAccounts :many
SELECT a.*,
       coalesce((SELECT sum(t.amount) FROM transactions t WHERE t.account_id = a.id AND t.voided_at IS NULL), 0)::numeric(20,4) AS transactions_total,
       (SELECT count(*) FROM transactions t WHERE t.account_id = a.id AND t.voided_at IS NULL)::int AS transaction_count
FROM financial_accounts a
WHERE (@include_archived::boolean OR a.archived_at IS NULL)
  AND (sqlc.narg(cursor_name)::text IS NULL OR (lower(a.name), a.id) > (sqlc.narg(cursor_name)::text, sqlc.narg(cursor_id)::uuid))
ORDER BY lower(a.name), a.id
LIMIT @row_limit;

-- name: FinanceUpdateAccount :one
UPDATE financial_accounts
SET name = $2, kind = $3, currency = $4, institution = $5, opening_balance = $6, opening_date = $7, notes = $8, payment_details = $9, updated_at = now()
WHERE id = $1
RETURNING *;

-- name: FinanceSetAccountArchived :one
UPDATE financial_accounts
SET archived_at = CASE WHEN @archived::boolean THEN coalesce(archived_at, now()) ELSE NULL END, updated_at = now()
WHERE id = $1
RETURNING *;

-- All transactions, voided ones included: used before changing an account's
-- currency or opening date.
-- name: FinanceAccountTransactionStats :one
SELECT count(*)::int AS total, coalesce(min(occurred_on), '9999-12-31')::date AS first_on
FROM transactions WHERE account_id = $1;

-- ── Transactions ───────────────────────────────────────────────────────────

-- name: FinanceCreateTransaction :one
INSERT INTO transactions (account_id, kind, occurred_on, amount, description, counterparty, category,
                          payment_id, transfer_id, conversion_id, related_transaction_id)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
RETURNING *;

-- name: FinanceGetTransaction :one
SELECT t.*, a.name AS account_name, a.currency AS account_currency
FROM transactions t
JOIN financial_accounts a ON a.id = t.account_id
WHERE t.id = $1;

-- name: FinanceLockTransaction :one
SELECT * FROM transactions WHERE id = $1 FOR UPDATE;

-- Newest first. The cursor is the last row's (occurred_on, created_at, id).
-- name: FinanceListAccountTransactions :many
SELECT t.*, a.name AS account_name, a.currency AS account_currency
FROM transactions t
JOIN financial_accounts a ON a.id = t.account_id
WHERE t.account_id = @account_id
  AND (@include_voided::boolean OR t.voided_at IS NULL)
  AND (sqlc.narg(from_date)::date IS NULL OR t.occurred_on >= sqlc.narg(from_date))
  AND (sqlc.narg(to_date)::date IS NULL OR t.occurred_on <= sqlc.narg(to_date))
  AND (sqlc.narg(cursor_on)::date IS NULL
       OR (t.occurred_on, t.created_at, t.id) < (sqlc.narg(cursor_on)::date, sqlc.narg(cursor_at)::timestamptz, sqlc.narg(cursor_id)::uuid))
ORDER BY t.occurred_on DESC, t.created_at DESC, t.id DESC
LIMIT @row_limit;

-- Sum of transactions (not voided) that sort after a point in the newest-first
-- order's reverse, i.e. that are newer than it. Used for running balances.
-- name: FinanceSumNewerTransactions :one
SELECT coalesce(sum(amount), 0)::numeric(20,4) AS total
FROM transactions
WHERE account_id = @account_id AND voided_at IS NULL
  AND (occurred_on, created_at, id) > (@on_date::date, @at::timestamptz, @id::uuid);

-- name: FinanceUpdateTransaction :one
UPDATE transactions
SET occurred_on = $2, amount = $3, description = $4, counterparty = $5, category = $6, updated_at = now()
WHERE id = $1
RETURNING *;

-- name: FinanceVoidTransactions :exec
UPDATE transactions SET voided_at = now(), void_reason = @reason, updated_at = now()
WHERE id = ANY(@ids::uuid[]) AND voided_at IS NULL;

-- Transactions made by a transfer, a conversion, or charged on a transaction.
-- name: FinanceLinkedTransactions :many
SELECT t.*, a.name AS account_name, a.currency AS account_currency
FROM transactions t
JOIN financial_accounts a ON a.id = t.account_id
WHERE (sqlc.narg(transfer_id)::uuid IS NOT NULL AND t.transfer_id = sqlc.narg(transfer_id))
   OR (sqlc.narg(conversion_id)::uuid IS NOT NULL AND t.conversion_id = sqlc.narg(conversion_id))
   OR (sqlc.narg(related_id)::uuid IS NOT NULL AND t.related_transaction_id = sqlc.narg(related_id))
ORDER BY t.created_at, t.id;

-- ── Transfers and conversions ──────────────────────────────────────────────

-- name: FinanceCreateTransfer :one
INSERT INTO transfers (from_account_id, to_account_id, amount_out, amount_in, fee, occurred_on, description)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING *;

-- name: FinanceGetTransfer :one
SELECT tr.*, fa.name AS from_account_name, fa.currency AS from_currency,
       ta.name AS to_account_name, ta.currency AS to_currency
FROM transfers tr
JOIN financial_accounts fa ON fa.id = tr.from_account_id
JOIN financial_accounts ta ON ta.id = tr.to_account_id
WHERE tr.id = $1;

-- name: FinanceVoidTransfer :one
UPDATE transfers SET voided_at = now(), void_reason = $2
WHERE id = $1 AND voided_at IS NULL
RETURNING *;

-- name: FinanceCreateConversion :one
INSERT INTO currency_conversions (from_account_id, to_account_id, source_currency, source_amount,
                                  destination_currency, destination_amount, rate, fee, occurred_on, description)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
RETURNING *;

-- name: FinanceGetConversion :one
SELECT c.*, fa.name AS from_account_name, ta.name AS to_account_name
FROM currency_conversions c
JOIN financial_accounts fa ON fa.id = c.from_account_id
JOIN financial_accounts ta ON ta.id = c.to_account_id
WHERE c.id = $1;

-- name: FinanceVoidConversion :one
UPDATE currency_conversions SET voided_at = now(), void_reason = $2
WHERE id = $1 AND voided_at IS NULL
RETURNING *;

-- ── Payment settlements and FX differences ─────────────────────────────────

-- name: FinanceLockPayment :one
SELECT p.id, p.client_id, p.currency, p.amount, p.received_on, p.voided_at, c.name AS client_name
FROM payments p
JOIN clients c ON c.id = p.client_id
WHERE p.id = $1
FOR UPDATE OF p;

-- name: FinanceSettledTotal :one
SELECT coalesce(sum(payment_amount), 0)::numeric(20,4) AS settled
FROM payment_settlements
WHERE payment_id = $1 AND voided_at IS NULL;

-- name: FinanceCreateSettlement :one
INSERT INTO payment_settlements (payment_id, account_id, deposit_transaction_id, fee_transaction_id,
    payment_currency, payment_amount, settled_currency, amount_credited, fee, gross_amount,
    actual_rate, market_rate, market_rate_date, market_rate_source, expected_amount, settled_on)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16)
RETURNING *;

-- name: FinanceGetSettlement :one
SELECT s.*, a.name AS account_name, d.amount AS fx_difference, d.id AS fx_difference_id
FROM payment_settlements s
JOIN financial_accounts a ON a.id = s.account_id
LEFT JOIN fx_differences d ON d.settlement_id = s.id
WHERE s.id = $1;

-- name: FinanceListPaymentSettlements :many
SELECT s.*, a.name AS account_name, d.amount AS fx_difference, d.id AS fx_difference_id
FROM payment_settlements s
JOIN financial_accounts a ON a.id = s.account_id
LEFT JOIN fx_differences d ON d.settlement_id = s.id
WHERE s.payment_id = $1
ORDER BY s.settled_on, s.created_at, s.id;

-- name: FinanceSettlementByTransaction :one
SELECT id FROM payment_settlements
WHERE deposit_transaction_id = $1 OR fee_transaction_id = $1
LIMIT 1;

-- name: FinanceLockSettlement :one
SELECT * FROM payment_settlements WHERE id = $1 FOR UPDATE;

-- name: FinanceVoidSettlement :exec
UPDATE payment_settlements SET voided_at = now(), void_reason = $2 WHERE id = $1;

-- name: FinanceCreateFxDifference :one
INSERT INTO fx_differences (settlement_id, currency, amount, occurred_on)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: FinanceVoidFxDifferences :exec
UPDATE fx_differences SET voided_at = now() WHERE settlement_id = $1 AND voided_at IS NULL;

-- name: FinanceListFxDifferences :many
SELECT d.*, s.payment_id, s.payment_currency, s.payment_amount, s.actual_rate, s.market_rate,
       s.market_rate_date, s.market_rate_source, a.name AS account_name, c.name AS client_name
FROM fx_differences d
JOIN payment_settlements s ON s.id = d.settlement_id
JOIN financial_accounts a ON a.id = s.account_id
JOIN payments p ON p.id = s.payment_id
JOIN clients c ON c.id = p.client_id
WHERE d.voided_at IS NULL AND d.occurred_on BETWEEN @from_date::date AND @to_date::date
ORDER BY d.occurred_on DESC, d.created_at DESC
LIMIT 200;

-- Payments not voided with an amount not yet recorded as landed in an account.
-- name: FinanceUnsettledPayments :many
SELECT p.id, p.client_id, c.name AS client_name, p.currency, p.amount, p.received_on, p.method, p.reference,
       coalesce((SELECT sum(s.payment_amount) FROM payment_settlements s WHERE s.payment_id = p.id AND s.voided_at IS NULL), 0)::numeric(20,4) AS settled
FROM payments p
JOIN clients c ON c.id = p.client_id
WHERE p.voided_at IS NULL
  AND p.amount > coalesce((SELECT sum(s.payment_amount) FROM payment_settlements s WHERE s.payment_id = p.id AND s.voided_at IS NULL), 0)
ORDER BY p.received_on DESC, p.created_at DESC
LIMIT 200;

-- ── Dashboard entries ──────────────────────────────────────────────────────
-- Each returns amounts with a currency and a date so internal/finance can total
-- them per currency, or convert them on a chosen basis.

-- Issued invoices by issue date.
-- name: FinanceInvoicedEntries :many
SELECT i.client_id, c.name AS client_name, i.currency::text AS currency, i.issue_date::date AS on_date, i.total AS amount
FROM invoices i
JOIN clients c ON c.id = i.client_id
WHERE i.status = 'issued' AND i.archived_at IS NULL
  AND i.issue_date BETWEEN @from_date::date AND @to_date::date;

-- Balances of issued invoices not fully paid.
-- name: FinanceOpenInvoiceEntries :many
SELECT i.currency::text AS currency, i.issue_date::date AS on_date, (i.total - i.amount_paid)::numeric(20,4) AS amount,
       (i.due_date IS NOT NULL AND i.due_date < @today::date)::boolean AS overdue
FROM invoices i
WHERE i.status = 'issued' AND i.archived_at IS NULL AND i.amount_paid < i.total;

-- Payments received (not voided), by received date.
-- name: FinanceCollectedEntries :many
SELECT p.currency::text AS currency, p.received_on AS on_date, sum(p.amount)::numeric(20,4) AS amount
FROM payments p
WHERE p.voided_at IS NULL AND p.received_on BETWEEN @from_date::date AND @to_date::date
GROUP BY p.currency, p.received_on;

-- Money in and out of accounts per currency, day and kind, without moves
-- between the owner's own accounts. fee_source says what a fee was charged on.
-- name: FinanceFlowEntries :many
SELECT a.currency::text AS currency, t.occurred_on AS on_date, t.kind,
       (CASE WHEN t.kind <> 'fee' THEN ''
             WHEN t.payment_id IS NOT NULL THEN 'settlement'
             WHEN t.transfer_id IS NOT NULL THEN 'transfer'
             WHEN t.conversion_id IS NOT NULL THEN 'conversion'
             ELSE 'other' END)::text AS fee_source,
       coalesce(sum(t.amount) FILTER (WHERE t.amount > 0), 0)::numeric(20,4) AS money_in,
       coalesce(sum(t.amount) FILTER (WHERE t.amount < 0), 0)::numeric(20,4) AS money_out
FROM transactions t
JOIN financial_accounts a ON a.id = t.account_id
WHERE t.voided_at IS NULL
  AND t.kind IN ('deposit', 'withdrawal', 'fee', 'adjustment')
  AND t.occurred_on BETWEEN @from_date::date AND @to_date::date
GROUP BY 1, 2, 3, 4;

-- name: FinanceFxDifferenceEntries :many
SELECT currency::text AS currency, occurred_on AS on_date, sum(amount)::numeric(20,4) AS amount
FROM fx_differences
WHERE voided_at IS NULL AND occurred_on BETWEEN @from_date::date AND @to_date::date
GROUP BY currency, occurred_on;

-- ── Shared ─────────────────────────────────────────────────────────────────

-- name: FinanceGetIdempotencyKey :one
SELECT * FROM idempotency_keys WHERE scope = $1 AND key = $2;

-- name: FinanceSaveIdempotencyKey :exec
INSERT INTO idempotency_keys (key, scope, request_hash, status, response)
VALUES ($1, $2, $3, $4, $5);

-- name: FinanceAddAudit :exec
INSERT INTO audit_log (action, entity_type, entity_id, data)
VALUES ($1, $2, $3, $4);
