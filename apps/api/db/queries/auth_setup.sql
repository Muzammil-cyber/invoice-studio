-- Queries for the first-run setup wizard (httpapi/auth.go). The business profile
-- feature owns the full profile CRUD; setup only creates the first, default one.

-- name: CreateSetupBusinessProfile :one
-- The owner's email starts as the business email; it can be changed later.
INSERT INTO business_profiles (name, default_currency, email, is_default)
VALUES ($1, $2, $3, true)
RETURNING id;
