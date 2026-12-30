-- Business profiles (used by internal/business and httpapi/business.go).

-- name: ListBusinessProfiles :many
SELECT * FROM business_profiles
WHERE sqlc.arg(include_archived)::boolean OR archived_at IS NULL
ORDER BY is_default DESC, archived_at IS NOT NULL, lower(name), created_at;

-- name: GetBusinessProfile :one
SELECT * FROM business_profiles WHERE id = $1;

-- name: GetDefaultBusinessProfile :one
SELECT * FROM business_profiles WHERE is_default AND archived_at IS NULL;

-- The first profile becomes the default.
-- name: CreateBusinessProfile :one
INSERT INTO business_profiles (
    name, legal_name, tagline, email, phone, website, address, country,
    tax_id_label, tax_id, default_currency, default_payment_terms,
    default_template_id, default_notes, default_footer, payment_details,
    invoice_prefix, invoice_number_format, estimate_prefix, estimate_number_format, locale, receiving_account_id, is_default
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8,
    $9, $10, $11, $12,
    $13, $14, $15, $16,
    $17, $18, $19, $20, $21, $22, NOT EXISTS (SELECT 1 FROM business_profiles WHERE is_default)
)
RETURNING *;

-- name: UpdateBusinessProfile :one
UPDATE business_profiles SET
    name = $2, legal_name = $3, tagline = $4, email = $5, phone = $6,
    website = $7, address = $8, country = $9, tax_id_label = $10, tax_id = $11,
    default_currency = $12, default_payment_terms = $13, default_template_id = $14,
    default_notes = $15, default_footer = $16, payment_details = $17,
    invoice_prefix = $18, invoice_number_format = $19, estimate_prefix = $20,
    estimate_number_format = $21, locale = $22, receiving_account_id = $23, updated_at = now()
WHERE id = $1
RETURNING *;

-- The default profile can't be archived: no row is returned for it.
-- name: ArchiveBusinessProfile :one
UPDATE business_profiles SET archived_at = COALESCE(archived_at, now()), updated_at = now()
WHERE id = $1 AND NOT is_default
RETURNING *;

-- name: UnarchiveBusinessProfile :one
UPDATE business_profiles SET archived_at = NULL, updated_at = now()
WHERE id = $1
RETURNING *;

-- Run in the same transaction as SetDefaultBusinessProfile.
-- name: ClearDefaultBusinessProfile :exec
UPDATE business_profiles SET is_default = false, updated_at = now()
WHERE is_default AND id <> $1;

-- Archived profiles can't become the default: no row is returned for them.
-- name: SetDefaultBusinessProfile :one
UPDATE business_profiles SET is_default = true, updated_at = now()
WHERE id = $1 AND archived_at IS NULL
RETURNING *;

-- name: SetBusinessProfileLogo :one
UPDATE business_profiles SET logo_file_id = $2, updated_at = now()
WHERE id = $1
RETURNING *;

-- The next invoice sequence value for a profile and period, without allocating it.
-- name: PeekBusinessInvoiceSequence :one
SELECT COALESCE(
    (SELECT next_value FROM invoice_number_sequences
     WHERE business_profile_id = $1 AND period = $2),
    1
)::bigint AS next_value;
