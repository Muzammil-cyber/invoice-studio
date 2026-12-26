-- +goose Up
-- Phase 6 wave 2: bank-statement CSV import, reconciliation and expense ↔
-- transaction links. Rules: docs/financial-rules.md ("Bank statements and
-- reconciliation").
--
-- Imported statement rows become ordinary transactions (source = 'import') that
-- keep the raw CSV row they came from. Reconciling one with a record already in
-- the books (a settlement, transfer, conversion, fee or hand-entered transaction)
-- voids the imported copy and points it at that record (matched_transaction_id),
-- so the money is never counted twice. Nothing here is ever matched automatically.

-- One upload of a statement file into an account.
CREATE TABLE bank_imports (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    account_id  uuid NOT NULL REFERENCES financial_accounts (id),
    filename    text NOT NULL DEFAULT '',
    mapping     jsonb NOT NULL,          -- the column mapping and formats used
    total_rows  int NOT NULL CHECK (total_rows >= 0),
    imported    int NOT NULL CHECK (imported >= 0),
    duplicates  int NOT NULL CHECK (duplicates >= 0),
    invalid     int NOT NULL CHECK (invalid >= 0),
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX bank_imports_account ON bank_imports (account_id, created_at DESC);

-- The last column mapping used for an account, offered on its next import.
CREATE TABLE bank_import_mappings (
    account_id uuid PRIMARY KEY REFERENCES financial_accounts (id),
    mapping    jsonb NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now()
);

ALTER TABLE transactions
    ADD COLUMN source                 text NOT NULL DEFAULT 'entered' CHECK (source IN ('entered', 'import')),
    ADD COLUMN bank_import_id         uuid REFERENCES bank_imports (id),
    ADD COLUMN raw_row                jsonb,                    -- the statement row as it was in the file
    ADD COLUMN reference              text NOT NULL DEFAULT '', -- the statement's reference, if any
    ADD COLUMN statement_balance      numeric(20,4),            -- the statement's running balance, if given
    ADD COLUMN reconciled_at          timestamptz,
    -- An imported row reconciled with a record already in the books: the record it is.
    ADD COLUMN matched_transaction_id uuid REFERENCES transactions (id),
    ADD CONSTRAINT transactions_import_source CHECK ((source = 'import') = (bank_import_id IS NOT NULL)),
    ADD CONSTRAINT transactions_import_raw CHECK (source <> 'import' OR raw_row IS NOT NULL),
    ADD CONSTRAINT transactions_match_import CHECK (matched_transaction_id IS NULL OR (source = 'import' AND voided_at IS NOT NULL));
CREATE INDEX transactions_dedupe ON transactions (account_id, occurred_on, amount);
CREATE INDEX transactions_matched ON transactions (matched_transaction_id) WHERE matched_transaction_id IS NOT NULL;
CREATE INDEX transactions_unreconciled ON transactions (account_id, occurred_on)
    WHERE reconciled_at IS NULL AND voided_at IS NULL;

-- The account transaction that paid an expense.
ALTER TABLE expenses ADD COLUMN transaction_id uuid REFERENCES transactions (id);
CREATE UNIQUE INDEX expenses_transaction ON expenses (transaction_id)
    WHERE transaction_id IS NOT NULL AND archived_at IS NULL;

-- +goose Down
DROP INDEX expenses_transaction;
ALTER TABLE expenses DROP COLUMN transaction_id;
DROP INDEX transactions_unreconciled, transactions_matched, transactions_dedupe;
ALTER TABLE transactions
    DROP CONSTRAINT transactions_match_import,
    DROP CONSTRAINT transactions_import_raw,
    DROP CONSTRAINT transactions_import_source,
    DROP COLUMN matched_transaction_id,
    DROP COLUMN reconciled_at,
    DROP COLUMN statement_balance,
    DROP COLUMN reference,
    DROP COLUMN raw_row,
    DROP COLUMN bank_import_id,
    DROP COLUMN source;
DROP TABLE bank_import_mappings, bank_imports;
