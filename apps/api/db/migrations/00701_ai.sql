-- +goose Up
-- AI features (docs/PLAN.md §8). The provider, model and key are configured in
-- the environment only and never stored here.

-- One row per feature the owner has changed; a missing row means the feature
-- is off with its default context controls. Every feature is also off while
-- no provider is configured, whatever this table says.
CREATE TABLE ai_feature_settings (
    feature    text PRIMARY KEY CHECK (feature IN ('design', 'invoice_writing', 'invoice_review', 'follow_ups', 'finance_qa', 'documents')),
    enabled    boolean NOT NULL DEFAULT false,
    context    jsonb NOT NULL DEFAULT '{}',   -- which data may be sent, e.g. {"clientNames": false}
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- Audit log of every request sent to an AI provider: what was sent (secrets
-- are never part of a request), what came back, token usage and timing.
CREATE TABLE ai_generations (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    feature       text NOT NULL,
    provider      text NOT NULL,
    model         text NOT NULL,
    request       jsonb NOT NULL,              -- skills, messages, tool calls and results
    response      jsonb NOT NULL DEFAULT 'null',
    outcome       text NOT NULL CHECK (outcome IN ('ok', 'invalid', 'rejected', 'error')),
    error         text NOT NULL DEFAULT '',
    input_tokens  bigint,
    output_tokens bigint,
    duration_ms   integer NOT NULL CHECK (duration_ms >= 0),
    created_at    timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX ai_generations_recent ON ai_generations (created_at DESC, id DESC);

-- +goose Down
DROP TABLE ai_generations, ai_feature_settings;
