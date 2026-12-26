-- Reconciliation and expense ↔ transaction links (used by internal/finance/recon.go
-- and internal/work/expense_links.go).

-- Book balance (every transaction not voided) and reconciled balance on a date.
-- name: ReconBalances :one
SELECT a.opening_balance,
       coalesce(sum(t.amount) FILTER (WHERE t.voided_at IS NULL AND t.occurred_on <= @as_of::date), 0)::numeric(20,4) AS book_total,
       coalesce(sum(t.amount) FILTER (WHERE t.voided_at IS NULL AND t.reconciled_at IS NOT NULL AND t.occurred_on <= @as_of::date), 0)::numeric(20,4) AS reconciled_total
FROM financial_accounts a
LEFT JOIN transactions t ON t.account_id = a.id
WHERE a.id = @account_id
GROUP BY a.id, a.opening_balance;

-- The statement's own running balance on a date: the last imported row on or
-- before it that had one (rows reconciled away still count: they are statement rows).
-- name: ReconStatementBalance :one
SELECT statement_balance::numeric(20,4) AS balance, occurred_on
FROM transactions
WHERE account_id = @account_id AND source = 'import' AND statement_balance IS NOT NULL
  AND occurred_on <= @as_of::date
ORDER BY occurred_on DESC, coalesce((raw_row->>'order')::int, 0) DESC, created_at DESC
LIMIT 1;

-- Transactions not voided and not reconciled, with what they belong to.
-- name: ReconUnreconciled :many
SELECT t.*, a.name AS account_name, a.currency AS account_currency,
       coalesce((SELECT sum(f.amount) FROM transactions f WHERE f.related_transaction_id = t.id AND f.voided_at IS NULL), 0)::numeric(20,4) AS fees_total,
       (SELECT count(*) FROM transactions f WHERE f.related_transaction_id = t.id AND f.voided_at IS NULL)::int AS fee_count,
       s.id AS settlement_id, coalesce(p.reference, '')::text AS payment_reference, e.id AS expense_id
FROM transactions t
JOIN financial_accounts a ON a.id = t.account_id
LEFT JOIN payment_settlements s ON s.deposit_transaction_id = t.id AND s.voided_at IS NULL
LEFT JOIN payments p ON p.id = t.payment_id
LEFT JOIN expenses e ON e.transaction_id = t.id AND e.archived_at IS NULL
WHERE t.account_id = @account_id AND t.voided_at IS NULL AND t.reconciled_at IS NULL
  AND t.occurred_on <= @to_date::date
ORDER BY t.occurred_on DESC, t.created_at DESC, t.id DESC
LIMIT 2000;

-- Expenses in a currency with no transaction linked yet, for suggestions.
-- name: ReconExpenseCandidates :many
SELECT e.id, e.expense_date, e.amount, e.vendor, e.description, e.category
FROM expenses e
WHERE e.archived_at IS NULL AND e.transaction_id IS NULL AND e.currency = @currency
  AND e.expense_date BETWEEN @from_date::date AND @to_date::date
ORDER BY e.expense_date, e.created_at
LIMIT 2000;

-- name: ReconMarkReconciled :exec
UPDATE transactions SET reconciled_at = now(), updated_at = now()
WHERE id = ANY(@ids::uuid[]) AND voided_at IS NULL AND reconciled_at IS NULL;

-- name: ReconClearReconciled :exec
UPDATE transactions SET reconciled_at = NULL, updated_at = now()
WHERE id = ANY(@ids::uuid[]);

-- Reconciles an imported row with a record in the books: the imported copy is
-- voided (so the money counts once) and points at the record.
-- name: ReconMatchImported :exec
UPDATE transactions
SET voided_at = now(), void_reason = @reason, matched_transaction_id = @target_id, reconciled_at = now(), updated_at = now()
WHERE id = @id;

-- name: ReconUnmatchImported :exec
UPDATE transactions
SET voided_at = NULL, void_reason = '', matched_transaction_id = NULL, reconciled_at = NULL, updated_at = now()
WHERE id = @id;

-- name: ReconImportsMatchedTo :many
SELECT * FROM transactions WHERE matched_transaction_id = ANY(@ids::uuid[]) ORDER BY created_at, id FOR UPDATE;

-- Fees charged on a transaction, not voided.
-- name: ReconFeesOf :many
SELECT * FROM transactions WHERE related_transaction_id = $1 AND voided_at IS NULL ORDER BY created_at, id;

-- name: ReconUnlinkExpenses :many
UPDATE expenses SET transaction_id = NULL, updated_at = now()
WHERE transaction_id = ANY(@ids::uuid[])
RETURNING id, transaction_id;

-- name: ReconExpenseForTransaction :one
SELECT id FROM expenses WHERE transaction_id = $1 AND archived_at IS NULL LIMIT 1;

-- name: ReconLinkExpense :execrows
UPDATE expenses SET transaction_id = @transaction_id, updated_at = now()
WHERE id = @id AND archived_at IS NULL;

-- name: ReconLockPaymentSettlements :many
SELECT * FROM payment_settlements WHERE payment_id = $1 AND voided_at IS NULL ORDER BY created_at, id FOR UPDATE;

-- Every transaction of an account in a period, oldest first, for CSV export.
-- name: ReconExportTransactions :many
SELECT t.*, a.name AS account_name, a.currency AS account_currency
FROM transactions t
JOIN financial_accounts a ON a.id = t.account_id
WHERE t.account_id = @account_id
  AND (@include_voided::boolean OR t.voided_at IS NULL)
  AND (sqlc.narg(from_date)::date IS NULL OR t.occurred_on >= sqlc.narg(from_date))
  AND (sqlc.narg(to_date)::date IS NULL OR t.occurred_on <= sqlc.narg(to_date))
ORDER BY t.occurred_on, t.created_at, t.id
LIMIT 50000;
