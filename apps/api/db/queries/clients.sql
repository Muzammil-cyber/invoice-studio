-- Client queries (used by internal/httpapi/clients.go and internal/clients).

-- name: CreateClient :one
INSERT INTO clients (name, contact_name, email, phone, address, country, tax_id_label, tax_id,
                     default_currency, payment_terms, notes)
VALUES (@name, @contact_name, @email, @phone, @address, sqlc.narg('country'), @tax_id_label, @tax_id,
        sqlc.narg('default_currency'), sqlc.narg('payment_terms'), @notes)
RETURNING *;

-- name: UpdateClient :one
UPDATE clients
SET name             = @name,
    contact_name     = @contact_name,
    email            = @email,
    phone            = @phone,
    address          = @address,
    country          = sqlc.narg('country'),
    tax_id_label     = @tax_id_label,
    tax_id           = @tax_id,
    default_currency = sqlc.narg('default_currency'),
    payment_terms    = sqlc.narg('payment_terms'),
    notes            = @notes,
    updated_at       = now()
WHERE id = @id
RETURNING *;

-- name: GetClient :one
SELECT * FROM clients WHERE id = $1;

-- ListClients pages through clients in a stable order (lower(name), id). q is a
-- LIKE pattern (already escaped, with % around it) or '' for no search. archived
-- is 'exclude', 'include' or 'only'. When has_cursor is set, rows start after
-- (after_name, after_id).
-- name: ListClients :many
SELECT sqlc.embed(clients), lower(clients.name)::text AS sort_name
FROM clients
WHERE (CASE @archived::text
           WHEN 'only' THEN archived_at IS NOT NULL
           WHEN 'include' THEN true
           ELSE archived_at IS NULL
       END)
  AND (@q::text = ''
       OR name ILIKE @q::text
       OR contact_name ILIKE @q::text
       OR email ILIKE @q::text)
  AND (NOT @has_cursor::boolean
       OR (lower(name), id) > (@after_name::text, @after_id::uuid))
ORDER BY lower(name), id
LIMIT @lim;

-- Outstanding balance per client and currency: what is still owed on issued,
-- non-archived invoices.
-- name: ClientOutstanding :many
SELECT client_id, currency, sum(total - amount_paid)::numeric(20,4) AS amount
FROM invoices
WHERE client_id = ANY(@client_ids::uuid[])
  AND status = 'issued'
  AND archived_at IS NULL
GROUP BY client_id, currency
HAVING sum(total - amount_paid) > 0
ORDER BY client_id, currency;

-- name: ClientCreditByCurrency :many
SELECT client_id, currency, credit AS amount
FROM client_credits
WHERE client_id = ANY(@client_ids::uuid[])
  AND credit > 0
ORDER BY client_id, currency;

-- name: ClientInvoiceCounts :many
SELECT status, count(*)::int AS count
FROM invoices
WHERE client_id = $1
GROUP BY status;

-- Money and work history, which a deleted client would take with it.
-- name: ClientHasRecords :one
SELECT EXISTS (SELECT 1 FROM invoices i WHERE i.client_id = @client_id::uuid)
    OR EXISTS (SELECT 1 FROM payments p WHERE p.client_id = @client_id::uuid)
    OR EXISTS (SELECT 1 FROM estimates s WHERE s.client_id = @client_id::uuid)
    OR EXISTS (SELECT 1 FROM expenses e WHERE e.client_id = @client_id::uuid)
    OR EXISTS (SELECT 1 FROM work_logs w JOIN projects j ON j.id = w.project_id WHERE j.client_id = @client_id::uuid)
    AS has_records;

-- A client's setup, removed before the client (only when it has no records).
-- name: ClientDeleteRuns :exec
DELETE FROM recurring_runs WHERE schedule_id IN (SELECT id FROM recurring_schedules WHERE client_id = $1);

-- name: ClientDeleteSchedules :exec
DELETE FROM recurring_schedules WHERE client_id = $1;

-- name: ClientDeleteContractFiles :exec
DELETE FROM contract_files WHERE contract_id IN (SELECT id FROM contracts WHERE client_id = $1);

-- name: ClientDeleteContracts :exec
DELETE FROM contracts WHERE client_id = $1;

-- name: ClientDeleteProjects :exec
DELETE FROM projects WHERE client_id = $1;

-- name: ArchiveClient :one
UPDATE clients
SET archived_at = coalesce(archived_at, now()), updated_at = now()
WHERE id = $1
RETURNING *;

-- name: UnarchiveClient :one
UPDATE clients
SET archived_at = NULL, updated_at = now()
WHERE id = $1
RETURNING *;

-- name: DeleteClient :execrows
DELETE FROM clients WHERE id = $1;

-- ClientKeys returns every client's name and email in lower case, for spotting
-- duplicates during CSV import.
-- name: ClientKeys :many
SELECT lower(name)::text AS name, lower(email)::text AS email FROM clients;
