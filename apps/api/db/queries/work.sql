-- Work management queries (used by internal/work): projects, contracts, work
-- logs, expenses and billing links. Names start with Project, Contract, WorkLog,
-- Expense or Work so they never clash with other features' queries.

-- ── Projects ───────────────────────────────────────────────────────────────

-- name: ProjectCreate :one
INSERT INTO projects (client_id, name, status, currency, hourly_rate, budget, notes,
                      payment_terms, billing_frequency, start_date, end_date)
VALUES (@client_id, @name, @status, @currency, sqlc.narg('hourly_rate'), sqlc.narg('budget'), @notes,
        sqlc.narg('payment_terms'), @billing_frequency, sqlc.narg('start_date'), sqlc.narg('end_date'))
RETURNING *;

-- name: ProjectUpdate :one
UPDATE projects
SET client_id = @client_id, name = @name, status = @status, currency = @currency,
    hourly_rate = sqlc.narg('hourly_rate'), budget = sqlc.narg('budget'), notes = @notes,
    payment_terms = sqlc.narg('payment_terms'), billing_frequency = @billing_frequency,
    start_date = sqlc.narg('start_date'), end_date = sqlc.narg('end_date'), updated_at = now()
WHERE id = @id
RETURNING *;

-- name: ProjectGet :one
SELECT p.*, c.name AS client_name
FROM projects p JOIN clients c ON c.id = p.client_id
WHERE p.id = $1;

-- name: ProjectGetForUpdate :one
SELECT * FROM projects WHERE id = $1 FOR UPDATE;

-- ProjectList pages through projects by (lower(name), id). status '' lists
-- everything except archived projects; 'all' includes them.
-- name: ProjectList :many
SELECT p.*, c.name AS client_name, lower(p.name)::text AS sort_name
FROM projects p JOIN clients c ON c.id = p.client_id
WHERE (sqlc.narg('client_id')::uuid IS NULL OR p.client_id = sqlc.narg('client_id')::uuid)
  AND (CASE @status::text
           WHEN '' THEN p.status <> 'archived'
           WHEN 'all' THEN true
           ELSE p.status = @status::text
       END)
  AND (@q::text = '' OR p.name ILIKE @q::text OR c.name ILIKE @q::text)
  AND (NOT @has_cursor::boolean OR (lower(p.name), p.id) > (@after_name::text, @after_id::uuid))
ORDER BY lower(p.name), p.id
LIMIT @lim;

-- Work logged on a project, per billing state, unit and currency.
-- name: ProjectWorkTotals :many
SELECT unit, currency, (invoice_id IS NOT NULL)::boolean AS billed, billable,
       count(*)::bigint AS entries,
       sum(quantity)::numeric(20,4) AS quantity,
       sum(amount)::numeric(20,4) AS amount
FROM work_logs
WHERE project_id = $1 AND archived_at IS NULL
GROUP BY unit, currency, (invoice_id IS NOT NULL), billable
ORDER BY unit, currency;

-- name: ProjectExpenseTotals :many
SELECT currency, (invoice_id IS NOT NULL)::boolean AS billed, billable,
       count(*)::bigint AS entries, sum(amount)::numeric(20,4) AS amount
FROM expenses
WHERE project_id = $1 AND archived_at IS NULL
GROUP BY currency, (invoice_id IS NOT NULL), billable
ORDER BY currency;

-- Invoices that work, expenses or estimates of a project were billed to, and
-- those its billing schedule made.
-- name: ProjectInvoices :many
SELECT i.id, i.number, i.status, i.currency, i.total, i.amount_paid, i.issue_date, i.due_date, i.created_at
FROM invoices i
WHERE i.id IN (
    SELECT w.invoice_id FROM work_logs w WHERE w.project_id = @project_id AND w.invoice_id IS NOT NULL
    UNION
    SELECT e.invoice_id FROM expenses e WHERE e.project_id = @project_id AND e.invoice_id IS NOT NULL
    UNION
    SELECT s.converted_invoice_id FROM estimates s WHERE s.project_id = @project_id AND s.converted_invoice_id IS NOT NULL
    UNION
    SELECT r.invoice_id FROM recurring_runs r
    JOIN recurring_schedules rs ON rs.id = r.schedule_id
    WHERE rs.project_id = @project_id AND r.invoice_id IS NOT NULL
)
ORDER BY i.issue_date DESC, i.created_at DESC
LIMIT 100;

-- ── Contracts ──────────────────────────────────────────────────────────────

-- name: ContractCreate :one
INSERT INTO contracts (client_id, project_id, title, start_date, end_date, notes,
                       rate, rate_unit, currency, payment_terms, billing_frequency)
VALUES (@client_id, sqlc.narg('project_id'), @title, sqlc.narg('start_date'), sqlc.narg('end_date'), @notes,
        sqlc.narg('rate'), @rate_unit, sqlc.narg('currency'), sqlc.narg('payment_terms'), @billing_frequency)
RETURNING *;

-- name: ContractUpdate :one
UPDATE contracts
SET client_id = @client_id, project_id = sqlc.narg('project_id'), title = @title,
    start_date = sqlc.narg('start_date'), end_date = sqlc.narg('end_date'), notes = @notes,
    rate = sqlc.narg('rate'), rate_unit = @rate_unit, currency = sqlc.narg('currency'),
    payment_terms = sqlc.narg('payment_terms'), billing_frequency = @billing_frequency, updated_at = now()
WHERE id = @id
RETURNING *;

-- name: ContractSetArchived :one
UPDATE contracts
SET archived_at = CASE WHEN @archived::boolean THEN coalesce(archived_at, now()) ELSE NULL END, updated_at = now()
WHERE id = @id
RETURNING *;

-- name: ContractGet :one
SELECT ct.*, c.name AS client_name, p.name AS project_name
FROM contracts ct
JOIN clients c ON c.id = ct.client_id
LEFT JOIN projects p ON p.id = ct.project_id
WHERE ct.id = $1;

-- ContractList pages by (created_at, id), newest first. expiring_before keeps
-- contracts that end on or before that date and haven't ended before today.
-- name: ContractList :many
SELECT ct.*, c.name AS client_name, p.name AS project_name
FROM contracts ct
JOIN clients c ON c.id = ct.client_id
LEFT JOIN projects p ON p.id = ct.project_id
WHERE (CASE WHEN @include_archived::boolean THEN true ELSE ct.archived_at IS NULL END)
  AND (sqlc.narg('client_id')::uuid IS NULL OR ct.client_id = sqlc.narg('client_id')::uuid)
  AND (sqlc.narg('project_id')::uuid IS NULL OR ct.project_id = sqlc.narg('project_id')::uuid)
  AND (sqlc.narg('expiring_before')::date IS NULL
       OR (ct.end_date IS NOT NULL AND ct.end_date >= @today::date AND ct.end_date <= sqlc.narg('expiring_before')::date))
  AND (@q::text = '' OR ct.title ILIKE @q::text OR c.name ILIKE @q::text)
  AND (NOT @has_cursor::boolean OR (ct.created_at, ct.id) < (@after_at::timestamptz, @after_id::uuid))
ORDER BY ct.created_at DESC, ct.id DESC
LIMIT @lim;

-- name: ContractAddFile :exec
INSERT INTO contract_files (contract_id, file_id) VALUES ($1, $2);

-- name: ContractRemoveFile :execrows
DELETE FROM contract_files WHERE contract_id = $1 AND file_id = $2;

-- name: ContractFiles :many
SELECT f.id, f.filename, f.content_type, f.size_bytes, cf.contract_id, cf.created_at
FROM contract_files cf JOIN files f ON f.id = cf.file_id
WHERE cf.contract_id = ANY(@contract_ids::uuid[])
ORDER BY cf.created_at, f.id;

-- ── Work logs ──────────────────────────────────────────────────────────────

-- name: WorkLogCreate :one
INSERT INTO work_logs (project_id, work_date, quantity, unit, description, billable, rate, currency, amount)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
RETURNING *;

-- name: WorkLogUpdate :one
UPDATE work_logs
SET project_id = @project_id, work_date = @work_date, quantity = @quantity, unit = @unit,
    description = @description, billable = @billable, rate = @rate, currency = @currency,
    amount = @amount, updated_at = now()
WHERE id = @id
RETURNING *;

-- name: WorkLogGetForUpdate :one
SELECT * FROM work_logs WHERE id = $1 FOR UPDATE;

-- name: WorkLogArchive :exec
UPDATE work_logs SET archived_at = now(), updated_at = now() WHERE id = $1;

-- name: WorkLogGet :one
SELECT w.*, p.name AS project_name, p.client_id, c.name AS client_name, i.number AS invoice_number, i.status AS invoice_status
FROM work_logs w
JOIN projects p ON p.id = w.project_id
JOIN clients c ON c.id = p.client_id
LEFT JOIN invoices i ON i.id = w.invoice_id
WHERE w.id = $1;

-- WorkLogList pages by (work_date, created_at, id), newest first. billed is
-- 'billed', 'unbilled' (billable and not billed yet) or '' for both.
-- name: WorkLogList :many
SELECT w.*, p.name AS project_name, p.client_id, c.name AS client_name, i.number AS invoice_number, i.status AS invoice_status
FROM work_logs w
JOIN projects p ON p.id = w.project_id
JOIN clients c ON c.id = p.client_id
LEFT JOIN invoices i ON i.id = w.invoice_id
WHERE w.archived_at IS NULL
  AND (sqlc.narg('project_id')::uuid IS NULL OR w.project_id = sqlc.narg('project_id')::uuid)
  AND (sqlc.narg('client_id')::uuid IS NULL OR p.client_id = sqlc.narg('client_id')::uuid)
  AND (sqlc.narg('invoice_id')::uuid IS NULL OR w.invoice_id = sqlc.narg('invoice_id')::uuid)
  AND (sqlc.narg('date_from')::date IS NULL OR w.work_date >= sqlc.narg('date_from')::date)
  AND (sqlc.narg('date_to')::date IS NULL OR w.work_date <= sqlc.narg('date_to')::date)
  AND (CASE @billed::text
           WHEN 'billed' THEN w.invoice_id IS NOT NULL
           WHEN 'unbilled' THEN w.invoice_id IS NULL AND w.billable
           ELSE true
       END)
  AND (NOT @has_cursor::boolean
       OR (w.work_date, w.created_at, w.id) < (@after_date::date, @after_at::timestamptz, @after_id::uuid))
ORDER BY w.work_date DESC, w.created_at DESC, w.id DESC
LIMIT @lim;

-- Totals for the same filter as WorkLogList, per unit and currency.
-- name: WorkLogTotals :many
SELECT w.unit, w.currency,
       count(*)::bigint AS entries,
       sum(w.quantity)::numeric(20,4) AS quantity,
       coalesce(sum(w.quantity) FILTER (WHERE w.billable), 0)::numeric(20,4) AS billable_quantity,
       coalesce(sum(w.amount) FILTER (WHERE w.billable), 0)::numeric(20,4) AS billable_amount,
       coalesce(sum(w.amount) FILTER (WHERE w.billable AND w.invoice_id IS NULL), 0)::numeric(20,4) AS unbilled_amount
FROM work_logs w
JOIN projects p ON p.id = w.project_id
WHERE w.archived_at IS NULL
  AND (sqlc.narg('project_id')::uuid IS NULL OR w.project_id = sqlc.narg('project_id')::uuid)
  AND (sqlc.narg('client_id')::uuid IS NULL OR p.client_id = sqlc.narg('client_id')::uuid)
  AND (sqlc.narg('invoice_id')::uuid IS NULL OR w.invoice_id = sqlc.narg('invoice_id')::uuid)
  AND (sqlc.narg('date_from')::date IS NULL OR w.work_date >= sqlc.narg('date_from')::date)
  AND (sqlc.narg('date_to')::date IS NULL OR w.work_date <= sqlc.narg('date_to')::date)
  AND (CASE @billed::text
           WHEN 'billed' THEN w.invoice_id IS NOT NULL
           WHEN 'unbilled' THEN w.invoice_id IS NULL AND w.billable
           ELSE true
       END)
GROUP BY w.unit, w.currency
ORDER BY w.unit, w.currency;

-- Billable, unbilled work to put on an invoice, locked so it can only be
-- billed once. ids, when given, limits it to those logs.
-- name: WorkLogLockUnbilled :many
SELECT w.*, p.name AS project_name, p.client_id
FROM work_logs w
JOIN projects p ON p.id = w.project_id
WHERE w.archived_at IS NULL AND w.billable AND w.invoice_id IS NULL
  AND (sqlc.narg('project_id')::uuid IS NULL OR w.project_id = sqlc.narg('project_id')::uuid)
  AND (sqlc.narg('client_id')::uuid IS NULL OR p.client_id = sqlc.narg('client_id')::uuid)
  AND (sqlc.narg('date_to')::date IS NULL OR w.work_date <= sqlc.narg('date_to')::date)
  AND (cardinality(@ids::uuid[]) = 0 OR w.id = ANY(@ids::uuid[]))
ORDER BY p.name, p.id, w.work_date, w.created_at, w.id
FOR UPDATE OF w;

-- name: WorkLogMarkBilled :execrows
UPDATE work_logs SET invoice_id = @invoice_id, updated_at = now()
WHERE id = ANY(@ids::uuid[]) AND invoice_id IS NULL AND billable AND archived_at IS NULL;

-- name: WorkLogUnbill :execrows
UPDATE work_logs SET invoice_id = NULL, updated_at = now() WHERE id = $1 AND invoice_id IS NOT NULL;

-- ── Expenses ───────────────────────────────────────────────────────────────

-- name: ExpenseCreate :one
INSERT INTO expenses (expense_date, amount, currency, category, vendor, description, client_id, project_id, billable)
VALUES (@expense_date, @amount, @currency, @category, @vendor, @description, sqlc.narg('client_id'), sqlc.narg('project_id'), @billable)
RETURNING *;

-- name: ExpenseUpdate :one
UPDATE expenses
SET expense_date = @expense_date, amount = @amount, currency = @currency, category = @category,
    vendor = @vendor, description = @description, client_id = sqlc.narg('client_id'),
    project_id = sqlc.narg('project_id'), billable = @billable, updated_at = now()
WHERE id = @id
RETURNING *;

-- name: ExpenseGetForUpdate :one
SELECT * FROM expenses WHERE id = $1 FOR UPDATE;

-- name: ExpenseArchive :exec
UPDATE expenses SET archived_at = now(), updated_at = now() WHERE id = $1;

-- name: ExpenseGet :one
SELECT e.*, c.name AS client_name, p.name AS project_name, i.number AS invoice_number, i.status AS invoice_status,
       t.account_id AS transaction_account_id, fa.name AS transaction_account_name, fa.currency AS transaction_currency,
       t.amount AS transaction_amount, t.occurred_on AS transaction_date, t.voided_at AS transaction_voided_at
FROM expenses e
LEFT JOIN clients c ON c.id = e.client_id
LEFT JOIN projects p ON p.id = e.project_id
LEFT JOIN invoices i ON i.id = e.invoice_id
LEFT JOIN transactions t ON t.id = e.transaction_id
LEFT JOIN financial_accounts fa ON fa.id = t.account_id
WHERE e.id = $1;

-- name: ExpenseList :many
SELECT e.*, c.name AS client_name, p.name AS project_name, i.number AS invoice_number, i.status AS invoice_status,
       t.account_id AS transaction_account_id, fa.name AS transaction_account_name, fa.currency AS transaction_currency,
       t.amount AS transaction_amount, t.occurred_on AS transaction_date, t.voided_at AS transaction_voided_at
FROM expenses e
LEFT JOIN clients c ON c.id = e.client_id
LEFT JOIN projects p ON p.id = e.project_id
LEFT JOIN invoices i ON i.id = e.invoice_id
LEFT JOIN transactions t ON t.id = e.transaction_id
LEFT JOIN financial_accounts fa ON fa.id = t.account_id
WHERE e.archived_at IS NULL
  AND (sqlc.narg('project_id')::uuid IS NULL OR e.project_id = sqlc.narg('project_id')::uuid)
  AND (sqlc.narg('client_id')::uuid IS NULL OR e.client_id = sqlc.narg('client_id')::uuid)
  AND (sqlc.narg('invoice_id')::uuid IS NULL OR e.invoice_id = sqlc.narg('invoice_id')::uuid)
  AND (sqlc.narg('date_from')::date IS NULL OR e.expense_date >= sqlc.narg('date_from')::date)
  AND (sqlc.narg('date_to')::date IS NULL OR e.expense_date <= sqlc.narg('date_to')::date)
  AND (@category::text = '' OR e.category = @category::text)
  AND (CASE @billed::text
           WHEN 'billed' THEN e.invoice_id IS NOT NULL
           WHEN 'unbilled' THEN e.invoice_id IS NULL AND e.billable
           ELSE true
       END)
  AND (@q::text = '' OR e.vendor ILIKE @q::text OR e.description ILIKE @q::text OR e.category ILIKE @q::text)
  AND (NOT @has_cursor::boolean
       OR (e.expense_date, e.created_at, e.id) < (@after_date::date, @after_at::timestamptz, @after_id::uuid))
ORDER BY e.expense_date DESC, e.created_at DESC, e.id DESC
LIMIT @lim;

-- name: ExpenseTotals :many
SELECT e.currency, count(*)::bigint AS entries, sum(e.amount)::numeric(20,4) AS amount,
       coalesce(sum(e.amount) FILTER (WHERE e.billable AND e.invoice_id IS NULL), 0)::numeric(20,4) AS unbilled_amount
FROM expenses e
WHERE e.archived_at IS NULL
  AND (sqlc.narg('project_id')::uuid IS NULL OR e.project_id = sqlc.narg('project_id')::uuid)
  AND (sqlc.narg('client_id')::uuid IS NULL OR e.client_id = sqlc.narg('client_id')::uuid)
  AND (sqlc.narg('invoice_id')::uuid IS NULL OR e.invoice_id = sqlc.narg('invoice_id')::uuid)
  AND (sqlc.narg('date_from')::date IS NULL OR e.expense_date >= sqlc.narg('date_from')::date)
  AND (sqlc.narg('date_to')::date IS NULL OR e.expense_date <= sqlc.narg('date_to')::date)
  AND (@category::text = '' OR e.category = @category::text)
  AND (CASE @billed::text
           WHEN 'billed' THEN e.invoice_id IS NOT NULL
           WHEN 'unbilled' THEN e.invoice_id IS NULL AND e.billable
           ELSE true
       END)
  AND (@q::text = '' OR e.vendor ILIKE @q::text OR e.description ILIKE @q::text OR e.category ILIKE @q::text)
GROUP BY e.currency
ORDER BY e.currency;

-- name: ExpenseCategories :many
SELECT DISTINCT category FROM expenses WHERE category <> '' AND archived_at IS NULL ORDER BY category;

-- name: ExpenseLockForBilling :many
SELECT e.*, p.client_id AS project_client_id
FROM expenses e
LEFT JOIN projects p ON p.id = e.project_id
WHERE e.id = ANY(@ids::uuid[])
ORDER BY e.expense_date, e.created_at, e.id
FOR UPDATE OF e;

-- name: ExpenseMarkBilled :execrows
UPDATE expenses SET invoice_id = @invoice_id, billed_as = @billed_as, updated_at = now()
WHERE id = ANY(@ids::uuid[]) AND invoice_id IS NULL AND billable AND archived_at IS NULL;

-- name: ExpenseUnbill :execrows
UPDATE expenses SET invoice_id = NULL, billed_as = NULL, updated_at = now() WHERE id = $1 AND invoice_id IS NOT NULL;

-- name: ExpenseAddFile :exec
INSERT INTO expense_files (expense_id, file_id) VALUES ($1, $2);

-- name: ExpenseRemoveFile :execrows
DELETE FROM expense_files WHERE expense_id = $1 AND file_id = $2;

-- name: ExpenseFiles :many
SELECT f.id, f.filename, f.content_type, f.size_bytes, ef.expense_id, ef.created_at
FROM expense_files ef JOIN files f ON f.id = ef.file_id
WHERE ef.expense_id = ANY(@expense_ids::uuid[])
ORDER BY ef.created_at, f.id;

-- ── Shared ─────────────────────────────────────────────────────────────────

-- name: WorkGetClient :one
SELECT id, name, archived_at, default_currency FROM clients WHERE id = $1;

-- name: WorkGetInvoice :one
SELECT id, client_id, status, currency, number FROM invoices WHERE id = $1;

-- name: WorkInsertAudit :exec
INSERT INTO audit_log (action, entity_type, entity_id, data) VALUES ($1, $2, $3, $4);

-- ── Unbilling ──────────────────────────────────────────────────────────────

-- Other entries billed to the same invoice in one grouped line (same project,
-- unit and rate), for recalculating that line when one entry is unbilled.
-- name: WorkLogBilledInGroup :many
SELECT w.*, p.name AS project_name
FROM work_logs w
JOIN projects p ON p.id = w.project_id
WHERE w.invoice_id = @invoice_id AND w.project_id = @project_id AND w.unit = @unit AND w.rate = @rate
  AND w.id <> @exclude_id AND w.archived_at IS NULL
ORDER BY w.work_date, w.created_at, w.id;

-- Releases billed items whose line or charge was removed from a draft, so they
-- can be billed again. removed and kept are line sources (see migration 10302).

-- name: InvoiceReleaseExpenses :execrows
UPDATE expenses SET invoice_id = NULL, billed_as = NULL, updated_at = now()
WHERE invoice_id = @invoice_id AND 'expense:' || id::text = ANY(@removed::text[]);

-- A time entry has its own line, or shares one with its project, unit and rate.
-- name: InvoiceReleaseWorkLogs :execrows
UPDATE work_logs SET invoice_id = NULL, updated_at = now()
WHERE invoice_id = @invoice_id
  AND ('work_log:' || id::text = ANY(@removed::text[])
    OR ('work_group:' || project_id::text || ':' || unit || ':' || trim_scale(rate)::text = ANY(@removed::text[])
      AND NOT ('work_log:' || id::text = ANY(@kept::text[]))));

-- Anything that makes a project part of the books: it then can't be deleted.
-- name: ProjectHasRecords :one
SELECT EXISTS (SELECT 1 FROM work_logs w WHERE w.project_id = @project_id::uuid)
    OR EXISTS (SELECT 1 FROM expenses e WHERE e.project_id = @project_id::uuid)
    OR EXISTS (SELECT 1 FROM estimates s WHERE s.project_id = @project_id::uuid)
    OR EXISTS (SELECT 1 FROM recurring_runs r JOIN recurring_schedules rs ON rs.id = r.schedule_id
               WHERE rs.project_id = @project_id::uuid AND r.invoice_id IS NOT NULL)
    AS has_records;

-- name: ProjectDeleteRuns :exec
DELETE FROM recurring_runs WHERE schedule_id IN (SELECT id FROM recurring_schedules WHERE project_id = @project_id::uuid);

-- name: ProjectDeleteSchedules :exec
DELETE FROM recurring_schedules WHERE project_id = @project_id::uuid;

-- name: ProjectUnlinkContracts :exec
UPDATE contracts SET project_id = NULL, updated_at = now() WHERE project_id = @project_id::uuid;

-- name: ProjectDelete :exec
DELETE FROM projects WHERE id = @id;
