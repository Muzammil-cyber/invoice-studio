-- Reports and dashboard figures (used by internal/finance/reports.go and
-- overview.go). Each returns amounts with a currency and a date so they can be
-- totalled per currency, or converted on a chosen basis.
--
-- An invoice belongs to a project when the work, expenses or estimate billed on it
-- belong to that project. project_count says how many projects that is: 0 is no
-- project, more than 1 is several (the invoice is then never split or counted twice).

-- Payments received (not voided), one row per payment.
-- name: ReportIncomeEntries :many
SELECT p.id, p.client_id, c.name AS client_name, p.currency::text AS currency, p.received_on AS on_date, p.amount
FROM payments p
JOIN clients c ON c.id = p.client_id
WHERE p.voided_at IS NULL AND p.received_on BETWEEN @from_date::date AND @to_date::date
ORDER BY p.received_on, p.id;

-- How payments received in a period were applied to invoices, per invoice project.
-- name: ReportIncomeAllocations :many
WITH links AS (
    SELECT w.invoice_id, w.project_id FROM work_logs w WHERE w.invoice_id IS NOT NULL
    UNION
    SELECT e.invoice_id, e.project_id FROM expenses e WHERE e.invoice_id IS NOT NULL AND e.project_id IS NOT NULL
    UNION
    SELECT s.converted_invoice_id, s.project_id FROM estimates s WHERE s.converted_invoice_id IS NOT NULL AND s.project_id IS NOT NULL
), inv_proj AS (
    SELECT invoice_id, count(DISTINCT project_id)::int AS n, min(project_id::text) AS project_id
    FROM links GROUP BY invoice_id
)
SELECT a.payment_id, coalesce(ip.n, 0)::int AS project_count,
       (CASE WHEN ip.n = 1 THEN ip.project_id ELSE '' END)::text AS project_id,
       coalesce((SELECT pr.name FROM projects pr WHERE ip.n = 1 AND pr.id::text = ip.project_id), '')::text AS project_name,
       sum(a.amount)::numeric(20,4) AS amount
FROM payment_allocations a
JOIN payments p ON p.id = a.payment_id
LEFT JOIN inv_proj ip ON ip.invoice_id = a.invoice_id
WHERE p.voided_at IS NULL AND p.received_on BETWEEN @from_date::date AND @to_date::date
GROUP BY a.payment_id, ip.n, ip.project_id;

-- Expenses (not deleted) by expense date.
-- name: ReportExpenseEntries :many
SELECT e.currency::text AS currency, e.expense_date AS on_date, e.amount,
       coalesce(e.client_id::text, '')::text AS client_id, coalesce(c.name, '')::text AS client_name,
       coalesce(e.project_id::text, '')::text AS project_id, coalesce(pr.name, '')::text AS project_name
FROM expenses e
LEFT JOIN clients c ON c.id = e.client_id
LEFT JOIN projects pr ON pr.id = e.project_id
WHERE e.archived_at IS NULL AND e.expense_date BETWEEN @from_date::date AND @to_date::date
ORDER BY e.expense_date, e.id;

-- Issued invoices in a period, with their project.
-- name: ReportInvoicedByProject :many
WITH links AS (
    SELECT w.invoice_id, w.project_id FROM work_logs w WHERE w.invoice_id IS NOT NULL
    UNION
    SELECT e.invoice_id, e.project_id FROM expenses e WHERE e.invoice_id IS NOT NULL AND e.project_id IS NOT NULL
    UNION
    SELECT s.converted_invoice_id, s.project_id FROM estimates s WHERE s.converted_invoice_id IS NOT NULL AND s.project_id IS NOT NULL
), inv_proj AS (
    SELECT invoice_id, count(DISTINCT project_id)::int AS n, min(project_id::text) AS project_id
    FROM links GROUP BY invoice_id
)
SELECT i.currency::text AS currency, i.issue_date::date AS on_date, i.total AS amount,
       coalesce(ip.n, 0)::int AS project_count,
       (CASE WHEN ip.n = 1 THEN ip.project_id ELSE '' END)::text AS project_id,
       coalesce((SELECT pr.name FROM projects pr WHERE ip.n = 1 AND pr.id::text = ip.project_id), '')::text AS project_name
FROM invoices i
LEFT JOIN inv_proj ip ON ip.invoice_id = i.id
WHERE i.status = 'issued' AND i.archived_at IS NULL
  AND i.issue_date BETWEEN @from_date::date AND @to_date::date;

-- Unpaid balances of invoices issued on or before a date, with their due date.
-- name: ReportAgingEntries :many
SELECT i.currency::text AS currency, i.issue_date::date AS issue_date, i.due_date,
       (i.total - i.amount_paid)::numeric(20,4) AS amount, c.name AS client_name
FROM invoices i
JOIN clients c ON c.id = i.client_id
WHERE i.status = 'issued' AND i.archived_at IS NULL AND i.amount_paid < i.total
  AND i.issue_date <= @as_of::date;
