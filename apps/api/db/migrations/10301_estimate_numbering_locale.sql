-- +goose Up
-- Per-profile estimate numbering, like invoices: a prefix and a format with the
-- same tokens ({prefix}, {year}, {seq} or {seq:N}). The defaults are exactly the
-- numbering used until now (EST-{year}-{seq:3}), and estimate_number_sequences
-- is untouched, so existing estimates keep their numbers and new ones continue
-- the same sequence.
--
-- locale picks the language of month names in recurring-invoice placeholders
-- such as {month} (see internal/locale). It never changes amounts.
ALTER TABLE business_profiles
    ADD COLUMN estimate_prefix        text NOT NULL DEFAULT 'EST',
    ADD COLUMN estimate_number_format text NOT NULL DEFAULT '{prefix}-{year}-{seq:3}',
    ADD COLUMN locale                 text NOT NULL DEFAULT 'en';

-- +goose Down
ALTER TABLE business_profiles
    DROP COLUMN estimate_prefix,
    DROP COLUMN estimate_number_format,
    DROP COLUMN locale;
