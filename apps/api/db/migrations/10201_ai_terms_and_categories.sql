-- +goose Up
-- AI wave 2 (docs/PLAN.md §8): the expense categorization switch, and billing
-- terms on contracts and projects so terms read from a contract (with AI or by
-- hand) have somewhere to go. Every term is optional; nothing here is filled in
-- without the owner confirming it.

ALTER TABLE ai_feature_settings DROP CONSTRAINT ai_feature_settings_feature_check;
ALTER TABLE ai_feature_settings ADD CONSTRAINT ai_feature_settings_feature_check
    CHECK (feature IN ('design', 'invoice_writing', 'invoice_review', 'follow_ups', 'finance_qa', 'documents',
                       'expense_categorization'));

-- The agreed terms as the contract states them.
ALTER TABLE contracts
    ADD COLUMN rate              numeric(20,4) CHECK (rate >= 0),
    ADD COLUMN rate_unit         text NOT NULL DEFAULT ''
        CHECK (rate_unit IN ('', 'hour', 'day', 'week', 'month', 'project', 'item')),
    ADD COLUMN currency          char(3),
    ADD COLUMN payment_terms     int CHECK (payment_terms BETWEEN 0 AND 365),
    ADD COLUMN billing_frequency text NOT NULL DEFAULT ''
        CHECK (billing_frequency IN ('', 'weekly', 'biweekly', 'monthly', 'quarterly', 'milestone', 'one_off'));

-- Project terms. payment_terms (days) is used for invoices billed from the
-- project's time and expenses; null falls back to the client's terms.
ALTER TABLE projects
    ADD COLUMN payment_terms     int CHECK (payment_terms BETWEEN 0 AND 365),
    ADD COLUMN billing_frequency text NOT NULL DEFAULT ''
        CHECK (billing_frequency IN ('', 'weekly', 'biweekly', 'monthly', 'quarterly', 'milestone', 'one_off')),
    ADD COLUMN start_date        date,
    ADD COLUMN end_date          date,
    ADD CONSTRAINT projects_dates_check CHECK (start_date IS NULL OR end_date IS NULL OR end_date >= start_date);

-- +goose Down
ALTER TABLE projects DROP CONSTRAINT projects_dates_check,
    DROP COLUMN end_date, DROP COLUMN start_date, DROP COLUMN billing_frequency, DROP COLUMN payment_terms;
ALTER TABLE contracts DROP COLUMN billing_frequency, DROP COLUMN payment_terms, DROP COLUMN currency,
    DROP COLUMN rate_unit, DROP COLUMN rate;
DELETE FROM ai_feature_settings WHERE feature = 'expense_categorization';
ALTER TABLE ai_feature_settings DROP CONSTRAINT ai_feature_settings_feature_check;
ALTER TABLE ai_feature_settings ADD CONSTRAINT ai_feature_settings_feature_check
    CHECK (feature IN ('design', 'invoice_writing', 'invoice_review', 'follow_ups', 'finance_qa', 'documents'));
