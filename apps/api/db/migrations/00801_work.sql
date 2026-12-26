-- +goose Up
-- Phase 6 part 1: freelancer work management. Projects, contracts (with file
-- attachments), estimates, work logs and expenses.
--
-- Billing links: a work log or expense is billed when invoice_id is set. The link
-- uses ON DELETE SET NULL, so deleting an invoice draft unbills everything that
-- was billed to it. Issued invoices are never deleted (only voided), so their
-- links stay. An estimate converted to an invoice keeps converted_invoice_id the
-- same way. Money columns are NUMERIC(20,4) with a currency, calculated in Go.

-- ── Projects ───────────────────────────────────────────────────────────────
CREATE TABLE projects (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    client_id   uuid NOT NULL REFERENCES clients (id),
    name        text NOT NULL CHECK (name <> ''),
    status      text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'paused', 'done', 'archived')),
    currency    char(3) NOT NULL,
    hourly_rate numeric(20,4) CHECK (hourly_rate >= 0),  -- default rate for new work logs
    budget      numeric(20,4) CHECK (budget > 0),        -- optional, in the project currency
    notes       text NOT NULL DEFAULT '',                -- private, never printed
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX projects_client ON projects (client_id);
CREATE INDEX projects_name ON projects (lower(name), id);

-- ── Contracts ──────────────────────────────────────────────────────────────
CREATE TABLE contracts (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    client_id   uuid NOT NULL REFERENCES clients (id),
    project_id  uuid REFERENCES projects (id),
    title       text NOT NULL CHECK (title <> ''),
    start_date  date,
    end_date    date,
    notes       text NOT NULL DEFAULT '',
    archived_at timestamptz,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    CHECK (start_date IS NULL OR end_date IS NULL OR end_date >= start_date)
);
CREATE INDEX contracts_client ON contracts (client_id);
CREATE INDEX contracts_end ON contracts (end_date) WHERE archived_at IS NULL;

-- Signed PDFs and scans. Removing an attachment removes the link; the file row stays.
CREATE TABLE contract_files (
    contract_id uuid NOT NULL REFERENCES contracts (id),
    file_id     uuid NOT NULL REFERENCES files (id),
    created_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (contract_id, file_id)
);

-- ── Estimates (quotes) ─────────────────────────────────────────────────────
-- Their own numbering per business profile, separate from invoices.
CREATE TABLE estimate_number_sequences (
    business_profile_id uuid NOT NULL REFERENCES business_profiles (id),
    period              text NOT NULL DEFAULT '',
    next_value          bigint NOT NULL DEFAULT 1 CHECK (next_value > 0),
    PRIMARY KEY (business_profile_id, period)
);

CREATE TABLE estimates (
    id                   uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    business_profile_id  uuid NOT NULL REFERENCES business_profiles (id),
    client_id            uuid NOT NULL REFERENCES clients (id),
    project_id           uuid REFERENCES projects (id),
    status               text NOT NULL DEFAULT 'draft'
                         CHECK (status IN ('draft', 'sent', 'accepted', 'declined', 'expired')),
    number               text NOT NULL,
    title                text NOT NULL DEFAULT 'Estimate',
    currency             char(3) NOT NULL,
    issue_date           date NOT NULL,
    valid_until          date NOT NULL CHECK (valid_until >= issue_date),
    reference            text NOT NULL DEFAULT '',
    notes                text NOT NULL DEFAULT '',
    footer               text NOT NULL DEFAULT '',
    tax_base             text NOT NULL DEFAULT 'after_discount' CHECK (tax_base IN ('after_discount', 'before_discount')),
    rounding_mode        text NOT NULL DEFAULT 'half_away_from_zero',
    discount_kind        text CHECK (discount_kind IN ('percent', 'fixed')),
    discount_value       numeric(20,4),
    template_id          text NOT NULL DEFAULT 'grid',
    subtotal             numeric(20,4) NOT NULL DEFAULT 0,
    discount_total       numeric(20,4) NOT NULL DEFAULT 0,
    tax_total            numeric(20,4) NOT NULL DEFAULT 0,
    charge_total         numeric(20,4) NOT NULL DEFAULT 0,
    total                numeric(20,4) NOT NULL DEFAULT 0,
    sent_at              timestamptz,
    decided_at           timestamptz,                 -- accepted, declined or expired
    converted_invoice_id uuid REFERENCES invoices (id) ON DELETE SET NULL,
    converted_at         timestamptz,
    archived_at          timestamptz,
    created_at           timestamptz NOT NULL DEFAULT now(),
    updated_at           timestamptz NOT NULL DEFAULT now(),
    CHECK ((discount_kind IS NULL) = (discount_value IS NULL))
);
CREATE UNIQUE INDEX estimates_number ON estimates (business_profile_id, number);
CREATE INDEX estimates_client ON estimates (client_id);
CREATE INDEX estimates_project ON estimates (project_id);
CREATE INDEX estimates_converted ON estimates (converted_invoice_id) WHERE converted_invoice_id IS NOT NULL;

CREATE TABLE estimate_line_items (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    estimate_id uuid NOT NULL REFERENCES estimates (id) ON DELETE CASCADE,
    position    int NOT NULL,
    description text NOT NULL,
    details     text NOT NULL DEFAULT '',
    quantity    numeric(20,4) NOT NULL CHECK (quantity > 0),
    unit        text NOT NULL DEFAULT '',
    unit_price  numeric(20,4) NOT NULL CHECK (unit_price >= 0),
    amount      numeric(20,4) NOT NULL,
    UNIQUE (estimate_id, position)
);

CREATE TABLE estimate_taxes (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    estimate_id uuid NOT NULL REFERENCES estimates (id) ON DELETE CASCADE,
    position    int NOT NULL,
    name        text NOT NULL,
    rate        numeric(9,4) NOT NULL CHECK (rate >= 0 AND rate <= 100),
    amount      numeric(20,4) NOT NULL,
    UNIQUE (estimate_id, position)
);

CREATE TABLE estimate_charges (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    estimate_id uuid NOT NULL REFERENCES estimates (id) ON DELETE CASCADE,
    position    int NOT NULL,
    name        text NOT NULL,
    amount      numeric(20,4) NOT NULL CHECK (amount >= 0),
    UNIQUE (estimate_id, position)
);

-- ── Work logs ──────────────────────────────────────────────────────────────
CREATE TABLE work_logs (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id  uuid NOT NULL REFERENCES projects (id),
    work_date   date NOT NULL,
    quantity    numeric(20,4) NOT NULL CHECK (quantity > 0),
    unit        text NOT NULL DEFAULT 'hrs',
    description text NOT NULL DEFAULT '',
    billable    boolean NOT NULL DEFAULT true,
    rate        numeric(20,4) NOT NULL DEFAULT 0 CHECK (rate >= 0),
    currency    char(3) NOT NULL,                     -- the project's currency when logged
    amount      numeric(20,4) NOT NULL DEFAULT 0,     -- round(quantity × rate), from internal/money
    invoice_id  uuid REFERENCES invoices (id) ON DELETE SET NULL,
    archived_at timestamptz,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    CHECK (invoice_id IS NULL OR billable)
);
CREATE INDEX work_logs_project ON work_logs (project_id, work_date);
CREATE INDEX work_logs_date ON work_logs (work_date, id);
CREATE INDEX work_logs_invoice ON work_logs (invoice_id) WHERE invoice_id IS NOT NULL;

-- ── Expenses ───────────────────────────────────────────────────────────────
CREATE TABLE expenses (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    expense_date date NOT NULL,
    amount       numeric(20,4) NOT NULL CHECK (amount > 0),
    currency     char(3) NOT NULL,
    category     text NOT NULL DEFAULT '',
    vendor       text NOT NULL DEFAULT '',
    description  text NOT NULL DEFAULT '',
    client_id    uuid REFERENCES clients (id),
    project_id   uuid REFERENCES projects (id),
    billable     boolean NOT NULL DEFAULT false,
    invoice_id   uuid REFERENCES invoices (id) ON DELETE SET NULL,
    billed_as    text CHECK (billed_as IN ('line', 'charge')),
    archived_at  timestamptz,
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now(),
    CHECK (invoice_id IS NULL OR billable)
);
CREATE INDEX expenses_date ON expenses (expense_date, id);
CREATE INDEX expenses_project ON expenses (project_id);
CREATE INDEX expenses_client ON expenses (client_id);
CREATE INDEX expenses_invoice ON expenses (invoice_id) WHERE invoice_id IS NOT NULL;

CREATE TABLE expense_files (
    expense_id uuid NOT NULL REFERENCES expenses (id),
    file_id    uuid NOT NULL REFERENCES files (id),
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (expense_id, file_id)
);

-- +goose Down
DROP TABLE expense_files, expenses, work_logs, estimate_charges, estimate_taxes, estimate_line_items,
    estimates, estimate_number_sequences, contract_files, contracts, projects;
