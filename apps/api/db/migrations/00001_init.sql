-- +goose Up
-- Invoice Studio schema for Phase 1 (platform) and Phase 2 (invoicing).
-- Money: NUMERIC(20,4) plus a currency code, never floats. Rounding to the currency's
-- minor units happens in Go (internal/money) before amounts are stored.
-- Records that financial data depends on are archived, never deleted.

-- ── Identity ───────────────────────────────────────────────────────────────
-- Exactly one owner per install (enforced by the unique index on a constant).
CREATE TABLE owner (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    email         text NOT NULL CHECK (email = lower(email) AND email <> ''),
    name          text NOT NULL,
    password_hash text NOT NULL,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX owner_single ON owner ((true));

-- Server-side sessions. The cookie holds a random token; only its SHA-256 is stored.
CREATE TABLE sessions (
    token_hash   text PRIMARY KEY,
    owner_id     uuid NOT NULL REFERENCES owner (id) ON DELETE CASCADE,
    user_agent   text NOT NULL DEFAULT '',
    ip           text NOT NULL DEFAULT '',
    created_at   timestamptz NOT NULL DEFAULT now(),
    last_seen_at timestamptz NOT NULL DEFAULT now(),
    expires_at   timestamptz NOT NULL
);
CREATE INDEX sessions_expires ON sessions (expires_at);

-- ── System ─────────────────────────────────────────────────────────────────
CREATE TABLE app_settings (
    key        text PRIMARY KEY,
    value      jsonb NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE audit_log (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    at          timestamptz NOT NULL DEFAULT now(),
    action      text NOT NULL,             -- e.g. invoice.issued, payment.recorded
    entity_type text NOT NULL,
    entity_id   uuid,
    data        jsonb NOT NULL DEFAULT '{}'
);
CREATE INDEX audit_log_entity ON audit_log (entity_type, entity_id);

-- Responses to requests sent with an Idempotency-Key, so retries don't repeat work.
CREATE TABLE idempotency_keys (
    key          text NOT NULL,
    scope        text NOT NULL,            -- e.g. "POST /api/v1/payments"
    request_hash text NOT NULL,
    status       int NOT NULL,
    response     jsonb NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (scope, key)
);

-- Uploaded and generated files. Bytes live in storage (internal/platform/storage).
CREATE TABLE files (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    kind         text NOT NULL,            -- logo | invoice_pdf | attachment
    filename     text NOT NULL,
    content_type text NOT NULL,
    size_bytes   bigint NOT NULL CHECK (size_bytes >= 0),
    sha256       text NOT NULL,
    storage_key  text NOT NULL UNIQUE,
    created_at   timestamptz NOT NULL DEFAULT now()
);

-- ── Business ───────────────────────────────────────────────────────────────
CREATE TABLE business_profiles (
    id                    uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name                  text NOT NULL CHECK (name <> ''),
    legal_name            text NOT NULL DEFAULT '',
    tagline               text NOT NULL DEFAULT '',   -- e.g. "Software engineering"
    email                 text NOT NULL DEFAULT '',
    phone                 text NOT NULL DEFAULT '',
    website               text NOT NULL DEFAULT '',
    address               text NOT NULL DEFAULT '',   -- multi-line, as printed
    country               char(2),                    -- ISO 3166-1 alpha-2
    tax_id_label          text NOT NULL DEFAULT '',   -- e.g. NTN, VAT, GSTIN
    tax_id                text NOT NULL DEFAULT '',
    logo_file_id          uuid REFERENCES files (id),
    default_currency      char(3) NOT NULL DEFAULT 'USD',
    default_payment_terms int NOT NULL DEFAULT 14 CHECK (default_payment_terms BETWEEN 0 AND 365),
    default_template_id   text NOT NULL DEFAULT 'grid',
    default_notes         text NOT NULL DEFAULT '',
    default_footer        text NOT NULL DEFAULT '',
    payment_details       jsonb NOT NULL DEFAULT '[]', -- [{"label": "Bank", "value": "…"}]
    invoice_prefix        text NOT NULL DEFAULT 'INV',
    invoice_number_format text NOT NULL DEFAULT '{prefix}-{year}-{seq:3}',
    is_default            boolean NOT NULL DEFAULT false,
    archived_at           timestamptz,
    created_at            timestamptz NOT NULL DEFAULT now(),
    updated_at            timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX business_profiles_one_default ON business_profiles ((true)) WHERE is_default;

-- Clients are shared by all business profiles.
CREATE TABLE clients (
    id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name             text NOT NULL CHECK (name <> ''),
    contact_name     text NOT NULL DEFAULT '',
    email            text NOT NULL DEFAULT '',
    phone            text NOT NULL DEFAULT '',
    address          text NOT NULL DEFAULT '',
    country          char(2),
    tax_id_label     text NOT NULL DEFAULT '',
    tax_id           text NOT NULL DEFAULT '',
    default_currency char(3),
    payment_terms    int CHECK (payment_terms BETWEEN 0 AND 365), -- null = profile default
    notes            text NOT NULL DEFAULT '',                    -- private, never printed
    archived_at      timestamptz,
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX clients_name ON clients (lower(name));

-- ── Invoicing ──────────────────────────────────────────────────────────────
-- Gap-free numbering: the row is locked (SELECT … FOR UPDATE) while a number is
-- allocated inside the issuing transaction. period is the year for formats that
-- contain {year}, otherwise ''.
CREATE TABLE invoice_number_sequences (
    business_profile_id uuid NOT NULL REFERENCES business_profiles (id),
    period              text NOT NULL DEFAULT '',
    next_value          bigint NOT NULL DEFAULT 1 CHECK (next_value > 0),
    PRIMARY KEY (business_profile_id, period)
);

CREATE TABLE invoices (
    id                  uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    business_profile_id uuid NOT NULL REFERENCES business_profiles (id),
    client_id           uuid NOT NULL REFERENCES clients (id),
    status              text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'issued', 'void')),
    number              text,                       -- assigned when issued
    title               text NOT NULL DEFAULT 'Invoice',
    currency            char(3) NOT NULL,
    issue_date          date,
    due_date            date,
    reference           text NOT NULL DEFAULT '',   -- client PO number etc.
    notes               text NOT NULL DEFAULT '',
    footer              text NOT NULL DEFAULT '',
    tax_base            text NOT NULL DEFAULT 'after_discount' CHECK (tax_base IN ('after_discount', 'before_discount')),
    rounding_mode       text NOT NULL DEFAULT 'half_away_from_zero',
    discount_kind       text CHECK (discount_kind IN ('percent', 'fixed')),
    discount_value      numeric(20,4),
    template_id         text NOT NULL DEFAULT 'grid',
    -- Frozen at issue so an issued invoice never changes when profiles, clients or
    -- templates change later.
    business_snapshot   jsonb,
    client_snapshot     jsonb,
    design_snapshot     jsonb,
    -- Calculated by internal/money and stored.
    subtotal            numeric(20,4) NOT NULL DEFAULT 0,
    discount_total      numeric(20,4) NOT NULL DEFAULT 0,
    tax_total           numeric(20,4) NOT NULL DEFAULT 0,
    charge_total        numeric(20,4) NOT NULL DEFAULT 0,
    total               numeric(20,4) NOT NULL DEFAULT 0,
    amount_paid         numeric(20,4) NOT NULL DEFAULT 0,
    issued_at           timestamptz,
    voided_at           timestamptz,
    void_reason         text NOT NULL DEFAULT '',
    replaces_invoice_id uuid REFERENCES invoices (id),
    archived_at         timestamptz,
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now(),
    CHECK ((discount_kind IS NULL) = (discount_value IS NULL)),
    CHECK (status = 'draft' OR (number IS NOT NULL AND issue_date IS NOT NULL AND issued_at IS NOT NULL)),
    CHECK (amount_paid >= 0 AND amount_paid <= total)
);
CREATE UNIQUE INDEX invoices_number ON invoices (business_profile_id, number) WHERE number IS NOT NULL;
CREATE INDEX invoices_client ON invoices (client_id);
CREATE INDEX invoices_status ON invoices (status, due_date);

CREATE TABLE invoice_line_items (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    invoice_id  uuid NOT NULL REFERENCES invoices (id) ON DELETE CASCADE,
    position    int NOT NULL,
    description text NOT NULL,
    details     text NOT NULL DEFAULT '',
    quantity    numeric(20,4) NOT NULL CHECK (quantity > 0),
    unit        text NOT NULL DEFAULT '',        -- hrs, days, items
    unit_price  numeric(20,4) NOT NULL CHECK (unit_price >= 0),
    amount      numeric(20,4) NOT NULL,
    UNIQUE (invoice_id, position)
);

-- Zero or more taxes on the whole invoice.
CREATE TABLE invoice_taxes (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    invoice_id uuid NOT NULL REFERENCES invoices (id) ON DELETE CASCADE,
    position   int NOT NULL,
    name       text NOT NULL,
    rate       numeric(9,4) NOT NULL CHECK (rate >= 0 AND rate <= 100),
    amount     numeric(20,4) NOT NULL,
    UNIQUE (invoice_id, position)
);

-- Extra charges (courier, passed-on fees). Not taxed in V1.
CREATE TABLE invoice_charges (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    invoice_id uuid NOT NULL REFERENCES invoices (id) ON DELETE CASCADE,
    position   int NOT NULL,
    name       text NOT NULL,
    amount     numeric(20,4) NOT NULL CHECK (amount >= 0),
    UNIQUE (invoice_id, position)
);

-- PDFs produced for issued invoices (bytes in storage via files).
CREATE TABLE generated_documents (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    invoice_id uuid NOT NULL REFERENCES invoices (id),
    file_id    uuid NOT NULL REFERENCES files (id),
    kind       text NOT NULL DEFAULT 'pdf',
    created_at timestamptz NOT NULL DEFAULT now()
);

-- ── Payments ───────────────────────────────────────────────────────────────
-- Money received from a client. It is applied to invoices through allocations;
-- whatever is not allocated is the client's credit in that currency.
CREATE TABLE payments (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    client_id   uuid NOT NULL REFERENCES clients (id),
    currency    char(3) NOT NULL,
    amount      numeric(20,4) NOT NULL CHECK (amount > 0),
    received_on date NOT NULL,
    method      text NOT NULL DEFAULT '',       -- bank transfer, Wise, PayPal, cash
    reference   text NOT NULL DEFAULT '',
    notes       text NOT NULL DEFAULT '',
    voided_at   timestamptz,
    void_reason text NOT NULL DEFAULT '',
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX payments_client ON payments (client_id, currency);

-- How much of a payment went to which invoice. Same currency as both.
CREATE TABLE payment_allocations (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    payment_id uuid NOT NULL REFERENCES payments (id),
    invoice_id uuid NOT NULL REFERENCES invoices (id),
    amount     numeric(20,4) NOT NULL CHECK (amount > 0),
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX payment_allocations_payment ON payment_allocations (payment_id);
CREATE INDEX payment_allocations_invoice ON payment_allocations (invoice_id);

-- Client credit per currency = payments not voided − their allocations.
CREATE VIEW client_credits AS
SELECT p.client_id,
       p.currency,
       (sum(p.amount) - coalesce(sum(a.allocated), 0))::numeric(20,4) AS credit
FROM payments p
LEFT JOIN (
    SELECT payment_id, sum(amount) AS allocated FROM payment_allocations GROUP BY payment_id
) a ON a.payment_id = p.id
WHERE p.voided_at IS NULL
GROUP BY p.client_id, p.currency;

-- +goose Down
DROP VIEW client_credits;
DROP TABLE payment_allocations, payments, generated_documents, invoice_charges, invoice_taxes,
    invoice_line_items, invoices, invoice_number_sequences, clients, business_profiles, files,
    idempotency_keys, audit_log, app_settings, sessions, owner;
