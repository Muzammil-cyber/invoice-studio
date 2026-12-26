-- +goose Up
-- Phase 5: international finance. Exchange-rate snapshots, accounts, transactions,
-- transfers, currency conversions, payment settlements and FX differences.
-- Rules: docs/financial-rules.md ("International finance"). Amounts are NUMERIC(20,4) in
-- the account's currency; rates are NUMERIC(30,12) and never rounded to minor units.
-- Balances are never stored: opening balance + Σ transactions that are not voided.

-- Dated exchange-rate snapshots: 1 base = rate quote, from a provider or entered by hand.
-- Snapshots are never changed. A provider stores one snapshot per pair and day (a second
-- fetch for the same day keeps the first); every manual entry is kept, the newest wins.
CREATE TABLE exchange_rates (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    base       char(3) NOT NULL,
    quote      char(3) NOT NULL,
    rate       numeric(30,12) NOT NULL CHECK (rate > 0),
    rate_date  date NOT NULL,
    source     text NOT NULL CHECK (source <> ''),   -- manual | currency-api | exchangerate-api
    fetched_at timestamptz NOT NULL DEFAULT now(),
    CHECK (base <> quote)
);
CREATE UNIQUE INDEX exchange_rates_provider_day ON exchange_rates (base, quote, rate_date, source)
    WHERE source <> 'manual';
CREATE INDEX exchange_rates_pair ON exchange_rates (base, quote, rate_date DESC);
CREATE INDEX exchange_rates_date ON exchange_rates (rate_date DESC, fetched_at DESC);

CREATE TABLE financial_accounts (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name            text NOT NULL CHECK (name <> ''),
    kind            text NOT NULL CHECK (kind IN ('bank', 'wallet', 'cash', 'card')),
    currency        char(3) NOT NULL,
    institution     text NOT NULL DEFAULT '',          -- e.g. Wise, Example Bank
    opening_balance numeric(20,4) NOT NULL DEFAULT 0,
    opening_date    date NOT NULL,
    notes           text NOT NULL DEFAULT '',
    archived_at     timestamptz,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX financial_accounts_name ON financial_accounts (lower(name), id);

-- Money between two of the owner's accounts. Its transactions link back here.
CREATE TABLE transfers (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    from_account_id uuid NOT NULL REFERENCES financial_accounts (id),
    to_account_id   uuid NOT NULL REFERENCES financial_accounts (id),
    amount_out      numeric(20,4) NOT NULL CHECK (amount_out > 0),   -- source currency
    amount_in       numeric(20,4) NOT NULL CHECK (amount_in > 0),    -- destination currency
    fee             numeric(20,4) NOT NULL DEFAULT 0 CHECK (fee >= 0), -- source currency
    occurred_on     date NOT NULL,
    description     text NOT NULL DEFAULT '',
    voided_at       timestamptz,
    void_reason     text NOT NULL DEFAULT '',
    created_at      timestamptz NOT NULL DEFAULT now(),
    CHECK (from_account_id <> to_account_id)
);

-- An exchange of one currency for another between two accounts.
CREATE TABLE currency_conversions (
    id                 uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    from_account_id    uuid NOT NULL REFERENCES financial_accounts (id),
    to_account_id      uuid NOT NULL REFERENCES financial_accounts (id),
    source_currency    char(3) NOT NULL,
    source_amount      numeric(20,4) NOT NULL CHECK (source_amount > 0),
    destination_currency char(3) NOT NULL,
    destination_amount numeric(20,4) NOT NULL CHECK (destination_amount > 0),
    rate               numeric(30,12) NOT NULL CHECK (rate > 0),     -- destination ÷ source
    fee                numeric(20,4) NOT NULL DEFAULT 0 CHECK (fee >= 0), -- source currency
    occurred_on        date NOT NULL,
    description        text NOT NULL DEFAULT '',
    voided_at          timestamptz,
    void_reason        text NOT NULL DEFAULT '',
    created_at         timestamptz NOT NULL DEFAULT now(),
    CHECK (from_account_id <> to_account_id),
    CHECK (source_currency <> destination_currency)
);

-- Money in or out of one account. amount is signed, in the account's currency.
CREATE TABLE transactions (
    id                    uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    account_id            uuid NOT NULL REFERENCES financial_accounts (id),
    kind                  text NOT NULL CHECK (kind IN ('deposit', 'withdrawal', 'fee', 'adjustment', 'transfer', 'conversion')),
    occurred_on           date NOT NULL,
    amount                numeric(20,4) NOT NULL CHECK (amount <> 0),
    description           text NOT NULL DEFAULT '',
    counterparty          text NOT NULL DEFAULT '',
    category              text NOT NULL DEFAULT '',
    payment_id            uuid REFERENCES payments (id),
    transfer_id           uuid REFERENCES transfers (id),
    conversion_id         uuid REFERENCES currency_conversions (id),
    -- A fee points at the deposit it was charged on.
    related_transaction_id uuid REFERENCES transactions (id),
    voided_at             timestamptz,
    void_reason           text NOT NULL DEFAULT '',
    created_at            timestamptz NOT NULL DEFAULT now(),
    updated_at            timestamptz NOT NULL DEFAULT now(),
    CHECK (kind <> 'deposit' OR amount > 0),
    CHECK (kind NOT IN ('withdrawal', 'fee') OR amount < 0)
);
CREATE INDEX transactions_account ON transactions (account_id, occurred_on DESC, created_at DESC, id DESC);
CREATE INDEX transactions_date ON transactions (occurred_on);
CREATE INDEX transactions_payment ON transactions (payment_id) WHERE payment_id IS NOT NULL;
CREATE INDEX transactions_transfer ON transactions (transfer_id) WHERE transfer_id IS NOT NULL;
CREATE INDEX transactions_conversion ON transactions (conversion_id) WHERE conversion_id IS NOT NULL;
CREATE INDEX transactions_related ON transactions (related_transaction_id) WHERE related_transaction_id IS NOT NULL;

-- Where (part of) a payment landed, at what actual rate, against which market rate.
CREATE TABLE payment_settlements (
    id                    uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    payment_id            uuid NOT NULL REFERENCES payments (id),
    account_id            uuid NOT NULL REFERENCES financial_accounts (id),
    deposit_transaction_id uuid NOT NULL REFERENCES transactions (id),
    fee_transaction_id    uuid REFERENCES transactions (id),
    payment_currency      char(3) NOT NULL,
    payment_amount        numeric(20,4) NOT NULL CHECK (payment_amount > 0), -- part of the payment settled
    settled_currency      char(3) NOT NULL,
    amount_credited       numeric(20,4) NOT NULL CHECK (amount_credited > 0), -- what the account gained
    fee                   numeric(20,4) NOT NULL DEFAULT 0 CHECK (fee >= 0),
    gross_amount          numeric(20,4) NOT NULL CHECK (gross_amount > 0),    -- credited + fee
    actual_rate           numeric(30,12) NOT NULL CHECK (actual_rate > 0),
    market_rate           numeric(30,12) NOT NULL CHECK (market_rate > 0),
    market_rate_date      date NOT NULL,
    market_rate_source    text NOT NULL,
    expected_amount       numeric(20,4) NOT NULL,
    settled_on            date NOT NULL,
    voided_at             timestamptz,
    void_reason           text NOT NULL DEFAULT '',
    created_at            timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX payment_settlements_payment ON payment_settlements (payment_id);

-- Realised FX gains (positive) and losses (negative), in the settlement currency.
CREATE TABLE fx_differences (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    kind          text NOT NULL DEFAULT 'payment_settlement' CHECK (kind IN ('payment_settlement')),
    settlement_id uuid NOT NULL REFERENCES payment_settlements (id),
    currency      char(3) NOT NULL,
    amount        numeric(20,4) NOT NULL,
    occurred_on   date NOT NULL,
    voided_at     timestamptz,
    created_at    timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX fx_differences_date ON fx_differences (occurred_on);

-- +goose Down
DROP TABLE fx_differences, payment_settlements, transactions, currency_conversions, transfers,
    financial_accounts, exchange_rates;
