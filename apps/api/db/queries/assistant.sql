-- Queries for AI features (internal/assistant). All read-only.

-- name: AssistantRecentIssuedInvoices :many
-- A client's most recent issued (not void) invoices, newest first.
SELECT id FROM invoices
WHERE client_id = $1 AND status = 'issued' AND archived_at IS NULL
ORDER BY issue_date DESC, created_at DESC
LIMIT sqlc.arg('row_limit');
