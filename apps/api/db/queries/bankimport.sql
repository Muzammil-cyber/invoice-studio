-- Bank-statement CSV import (used by internal/finance/bankimport.go).

-- name: BankImportGetMapping :one
SELECT mapping FROM bank_import_mappings WHERE account_id = $1;

-- name: BankImportSaveMapping :exec
INSERT INTO bank_import_mappings (account_id, mapping) VALUES ($1, $2)
ON CONFLICT (account_id) DO UPDATE SET mapping = excluded.mapping, updated_at = now();

-- name: BankImportCreate :one
INSERT INTO bank_imports (account_id, filename, mapping, total_rows, imported, duplicates, invalid)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING *;

-- name: BankImportList :many
SELECT * FROM bank_imports WHERE account_id = $1 ORDER BY created_at DESC, id DESC LIMIT 20;

-- Transactions a statement row could duplicate: on the account, in the file's
-- date range, not voided, plus every imported row ever (a row voided because it
-- was reconciled with a record in the books still counts as imported).
-- name: BankImportExisting :many
SELECT id, occurred_on, amount, description, reference
FROM transactions
WHERE account_id = @account_id
  AND occurred_on BETWEEN @from_date::date AND @to_date::date
  AND (voided_at IS NULL OR source = 'import')
ORDER BY occurred_on, created_at, id;

-- name: BankImportInsertTransactions :copyfrom
INSERT INTO transactions (account_id, kind, occurred_on, amount, description, category, source,
                          bank_import_id, raw_row, reference, statement_balance)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11);

-- name: BankImportLockAccount :one
SELECT * FROM financial_accounts WHERE id = $1 FOR UPDATE;
