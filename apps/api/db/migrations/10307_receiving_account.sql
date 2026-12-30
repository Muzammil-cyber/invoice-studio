-- +goose Up
-- Bank details are entered once, on the account. A business profile picks the
-- account it is paid into, and its invoices print that account's details.
ALTER TABLE financial_accounts ADD COLUMN payment_details jsonb NOT NULL DEFAULT '[]';
ALTER TABLE business_profiles ADD COLUMN receiving_account_id uuid REFERENCES financial_accounts (id);

-- +goose Down
ALTER TABLE business_profiles DROP COLUMN receiving_account_id;
ALTER TABLE financial_accounts DROP COLUMN payment_details;
