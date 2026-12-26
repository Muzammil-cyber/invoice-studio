-- AI wave 2 (internal/assistant, internal/financetools, internal/work terms).
-- Every name starts with AI so it never clashes with other features' queries.
-- Finance tool queries are read-only and total per currency, never across currencies.

-- ── Contract terms ─────────────────────────────────────────────────────────

-- name: AIContractLock :one
SELECT * FROM contracts WHERE id = $1 FOR UPDATE;

-- ── Expense categorization ─────────────────────────────────────────────────

-- Expenses to suggest a category for: the given ids, or (with no ids) the
-- newest uncategorized ones.
-- name: AIExpensesToCategorize :many
SELECT e.id, e.expense_date, e.amount, e.currency::text AS currency, e.category, e.vendor, e.description
FROM expenses e
WHERE e.archived_at IS NULL
  AND (CASE WHEN cardinality(@ids::uuid[]) > 0 THEN e.id = ANY(@ids::uuid[]) ELSE e.category = '' END)
ORDER BY e.expense_date DESC, e.created_at DESC, e.id DESC
LIMIT @row_limit;

-- Changes only the category: amounts, dates and currencies are never touched.
-- name: AIExpenseSetCategory :one
UPDATE expenses SET category = @category, updated_at = now()
WHERE id = @id AND archived_at IS NULL
RETURNING id, category;

-- name: AIExpenseGetForCategory :one
SELECT id, category, archived_at FROM expenses WHERE id = $1 FOR UPDATE;

-- name: AIExpenseCategories :many
SELECT category, count(*)::bigint AS uses
FROM expenses WHERE category <> '' AND archived_at IS NULL
GROUP BY category ORDER BY count(*) DESC, category
LIMIT 200;

-- ── Finance tools: accounts and money movement ─────────────────────────────

-- Balance = opening balance + transactions on or before as_of that aren't voided.
-- name: AIToolAccounts :many
SELECT a.id, a.name, a.kind, a.currency::text AS currency, a.institution, a.opening_balance, a.opening_date,
       (a.archived_at IS NOT NULL)::boolean AS archived,
       (a.opening_balance + coalesce((SELECT sum(t.amount) FROM transactions t
                  WHERE t.account_id = a.id AND t.voided_at IS NULL AND t.occurred_on <= @as_of::date), 0))::numeric(20,4) AS balance,
       (SELECT count(*) FROM transactions t WHERE t.account_id = a.id AND t.voided_at IS NULL AND t.occurred_on <= @as_of::date)::bigint AS transaction_count
FROM financial_accounts a
WHERE (@include_archived::boolean OR a.archived_at IS NULL)
ORDER BY lower(a.name), a.id;

-- name: AIToolTransactions :many
SELECT t.id, t.kind, t.occurred_on, t.amount, t.description, t.counterparty, t.category,
       a.id AS account_id, a.name AS account_name, a.currency::text AS currency
FROM transactions t
JOIN financial_accounts a ON a.id = t.account_id
WHERE t.voided_at IS NULL
  AND (sqlc.narg('account_id')::uuid IS NULL OR t.account_id = sqlc.narg('account_id')::uuid)
  AND (sqlc.narg('kind')::text IS NULL OR t.kind = sqlc.narg('kind')::text)
  AND t.occurred_on >= @from_date::date AND t.occurred_on <= @to_date::date
ORDER BY t.occurred_on DESC, t.created_at DESC, t.id DESC
LIMIT @row_limit;

-- Money in and out per account currency and kind over a period.
-- name: AIToolTransactionTotals :many
SELECT a.currency::text AS currency, t.kind,
       count(*)::bigint AS transaction_count,
       coalesce(sum(t.amount) FILTER (WHERE t.amount > 0), 0)::numeric(20,4) AS money_in,
       coalesce(sum(t.amount) FILTER (WHERE t.amount < 0), 0)::numeric(20,4) AS money_out
FROM transactions t
JOIN financial_accounts a ON a.id = t.account_id
WHERE t.voided_at IS NULL
  AND (sqlc.narg('account_id')::uuid IS NULL OR t.account_id = sqlc.narg('account_id')::uuid)
  AND (sqlc.narg('kind')::text IS NULL OR t.kind = sqlc.narg('kind')::text)
  AND t.occurred_on >= @from_date::date AND t.occurred_on <= @to_date::date
GROUP BY a.currency, t.kind
ORDER BY a.currency, t.kind;

-- name: AIToolTransfers :many
SELECT tr.id, tr.occurred_on, tr.amount_out, tr.amount_in, tr.fee, tr.description,
       fa.name AS from_account, fa.currency::text AS from_currency,
       ta.name AS to_account, ta.currency::text AS to_currency
FROM transfers tr
JOIN financial_accounts fa ON fa.id = tr.from_account_id
JOIN financial_accounts ta ON ta.id = tr.to_account_id
WHERE tr.voided_at IS NULL
  AND tr.occurred_on >= @from_date::date AND tr.occurred_on <= @to_date::date
ORDER BY tr.occurred_on DESC, tr.created_at DESC
LIMIT @row_limit;

-- name: AIToolConversions :many
SELECT cv.id, cv.occurred_on, cv.source_currency::text AS source_currency, cv.source_amount,
       cv.destination_currency::text AS destination_currency, cv.destination_amount, cv.rate, cv.fee, cv.description,
       fa.name AS from_account, ta.name AS to_account
FROM currency_conversions cv
JOIN financial_accounts fa ON fa.id = cv.from_account_id
JOIN financial_accounts ta ON ta.id = cv.to_account_id
WHERE cv.voided_at IS NULL
  AND cv.occurred_on >= @from_date::date AND cv.occurred_on <= @to_date::date
ORDER BY cv.occurred_on DESC, cv.created_at DESC
LIMIT @row_limit;

-- Realised FX gains (positive) and losses (negative) per settlement currency.
-- name: AIToolFxTotals :many
SELECT currency::text AS currency,
       count(*)::bigint AS entry_count,
       coalesce(sum(amount) FILTER (WHERE amount > 0), 0)::numeric(20,4) AS gains,
       coalesce(sum(amount) FILTER (WHERE amount < 0), 0)::numeric(20,4) AS losses,
       coalesce(sum(amount), 0)::numeric(20,4) AS net
FROM fx_differences
WHERE voided_at IS NULL AND occurred_on >= @from_date::date AND occurred_on <= @to_date::date
GROUP BY currency
ORDER BY currency;

-- name: AIToolFxEntries :many
SELECT d.occurred_on, d.currency::text AS currency, d.amount,
       s.payment_currency::text AS payment_currency, s.payment_amount, s.actual_rate, s.market_rate,
       s.market_rate_date, s.market_rate_source, a.name AS account_name, c.id AS client_id, c.name AS client_name
FROM fx_differences d
JOIN payment_settlements s ON s.id = d.settlement_id
JOIN financial_accounts a ON a.id = s.account_id
JOIN payments p ON p.id = s.payment_id
JOIN clients c ON c.id = p.client_id
WHERE d.voided_at IS NULL AND d.occurred_on >= @from_date::date AND d.occurred_on <= @to_date::date
ORDER BY d.occurred_on DESC, d.created_at DESC
LIMIT @row_limit;

-- Fees per currency and what they were charged on.
-- name: AIToolFees :many
SELECT a.currency::text AS currency,
       (CASE WHEN t.payment_id IS NOT NULL THEN 'payment'
             WHEN t.transfer_id IS NOT NULL THEN 'transfer'
             WHEN t.conversion_id IS NOT NULL THEN 'conversion'
             ELSE 'other' END)::text AS charged_on,
       count(*)::bigint AS fee_count,
       (-coalesce(sum(t.amount), 0))::numeric(20,4) AS total
FROM transactions t
JOIN financial_accounts a ON a.id = t.account_id
WHERE t.voided_at IS NULL AND t.kind = 'fee'
  AND t.occurred_on >= @from_date::date AND t.occurred_on <= @to_date::date
GROUP BY 1, 2
ORDER BY 1, 2;

-- ── Finance tools: expenses, projects and time ─────────────────────────────

-- group_by: category | project | client | month | vendor.
-- name: AIToolExpenseTotals :many
SELECT e.currency::text AS currency,
       (CASE @group_by::text
            WHEN 'project' THEN coalesce(p.id::text, '')
            WHEN 'client' THEN coalesce(coalesce(e.client_id, p.client_id)::text, '')
            WHEN 'month' THEN to_char(e.expense_date, 'YYYY-MM')
            WHEN 'vendor' THEN e.vendor
            ELSE e.category END)::text AS group_key,
       (CASE @group_by::text
            WHEN 'project' THEN coalesce(p.name, '')
            WHEN 'client' THEN coalesce(c.name, '')
            ELSE '' END)::text AS group_name,
       count(*)::bigint AS expense_count,
       sum(e.amount)::numeric(20,4) AS total,
       coalesce(sum(e.amount) FILTER (WHERE e.billable), 0)::numeric(20,4) AS billable,
       coalesce(sum(e.amount) FILTER (WHERE e.invoice_id IS NOT NULL), 0)::numeric(20,4) AS billed
FROM expenses e
LEFT JOIN projects p ON p.id = e.project_id
LEFT JOIN clients c ON c.id = coalesce(e.client_id, p.client_id)
WHERE e.archived_at IS NULL
  AND e.expense_date >= @from_date::date AND e.expense_date <= @to_date::date
  AND (sqlc.narg('currency')::text IS NULL OR e.currency = sqlc.narg('currency')::text)
  AND (sqlc.narg('category')::text IS NULL OR lower(e.category) = lower(sqlc.narg('category')::text))
  AND (sqlc.narg('project_id')::uuid IS NULL OR e.project_id = sqlc.narg('project_id')::uuid)
  AND (sqlc.narg('client_id')::uuid IS NULL OR coalesce(e.client_id, p.client_id) = sqlc.narg('client_id')::uuid)
GROUP BY 1, 2, 3
ORDER BY 1, sum(e.amount) DESC, 2;

-- name: AIToolExpenses :many
SELECT e.id, e.expense_date, e.amount, e.currency::text AS currency, e.category, e.vendor, e.description,
       e.billable, (e.invoice_id IS NOT NULL)::boolean AS billed,
       p.id AS project_id, p.name AS project_name, c.id AS client_id, c.name AS client_name
FROM expenses e
LEFT JOIN projects p ON p.id = e.project_id
LEFT JOIN clients c ON c.id = coalesce(e.client_id, p.client_id)
WHERE e.archived_at IS NULL
  AND e.expense_date >= @from_date::date AND e.expense_date <= @to_date::date
  AND (sqlc.narg('currency')::text IS NULL OR e.currency = sqlc.narg('currency')::text)
  AND (sqlc.narg('category')::text IS NULL OR lower(e.category) = lower(sqlc.narg('category')::text))
  AND (sqlc.narg('project_id')::uuid IS NULL OR e.project_id = sqlc.narg('project_id')::uuid)
  AND (sqlc.narg('client_id')::uuid IS NULL OR coalesce(e.client_id, p.client_id) = sqlc.narg('client_id')::uuid)
  AND (NOT @uncategorized::boolean OR e.category = '')
ORDER BY e.expense_date DESC, e.created_at DESC, e.id DESC
LIMIT @row_limit;

-- name: AIToolProjects :many
SELECT p.id, p.name, p.status, p.currency::text AS currency, p.hourly_rate, p.budget,
       p.payment_terms, p.billing_frequency, p.start_date, p.end_date,
       c.id AS client_id, c.name AS client_name
FROM projects p JOIN clients c ON c.id = p.client_id
WHERE (@include_archived::boolean OR p.status <> 'archived')
  AND (sqlc.narg('client_id')::uuid IS NULL OR p.client_id = sqlc.narg('client_id')::uuid)
ORDER BY lower(p.name), p.id;

-- Work logged per project, unit and currency over a period.
-- name: AIToolWorkTotals :many
SELECT w.project_id, w.unit, w.currency::text AS currency,
       count(*)::bigint AS entry_count,
       sum(w.quantity)::numeric(20,4) AS quantity,
       coalesce(sum(w.quantity) FILTER (WHERE w.billable), 0)::numeric(20,4) AS billable_quantity,
       coalesce(sum(w.amount) FILTER (WHERE w.billable AND w.invoice_id IS NOT NULL), 0)::numeric(20,4) AS billed_amount,
       coalesce(sum(w.amount) FILTER (WHERE w.billable AND w.invoice_id IS NULL), 0)::numeric(20,4) AS unbilled_amount
FROM work_logs w
JOIN projects p ON p.id = w.project_id
WHERE w.archived_at IS NULL
  AND w.work_date >= @from_date::date AND w.work_date <= @to_date::date
  AND (sqlc.narg('project_id')::uuid IS NULL OR w.project_id = sqlc.narg('project_id')::uuid)
  AND (sqlc.narg('client_id')::uuid IS NULL OR p.client_id = sqlc.narg('client_id')::uuid)
GROUP BY w.project_id, w.unit, w.currency
ORDER BY w.project_id, w.unit, w.currency;

-- Expenses per project and currency over a period.
-- name: AIToolProjectExpenseTotals :many
SELECT e.project_id, e.currency::text AS currency, count(*)::bigint AS expense_count,
       sum(e.amount)::numeric(20,4) AS total
FROM expenses e
WHERE e.archived_at IS NULL AND e.project_id IS NOT NULL
  AND e.expense_date >= @from_date::date AND e.expense_date <= @to_date::date
GROUP BY e.project_id, e.currency
ORDER BY e.project_id, e.currency;
