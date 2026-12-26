-- +goose Up
-- Saved designs. Built-in templates live in code (internal/design/templates);
-- these are the owner's own, usually started from a built-in. invoices.template_id
-- and business_profiles.default_template_id hold either a built-in id ("grid")
-- or a saved template's id as text. Issued invoices keep a frozen copy of the
-- design (invoices.design_snapshot), so editing a template never changes them.
CREATE TABLE templates (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name            text NOT NULL CHECK (name <> ''),
    based_on        text NOT NULL DEFAULT '',          -- built-in id it started from
    current_version integer NOT NULL DEFAULT 1,
    archived_at     timestamptz,                       -- hidden from lists; drafts using it still render
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now()
);

-- Every save is a new version; old versions are kept.
CREATE TABLE template_versions (
    template_id uuid NOT NULL REFERENCES templates (id) ON DELETE CASCADE,
    version     integer NOT NULL CHECK (version > 0),
    spec        jsonb NOT NULL,
    created_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (template_id, version)
);

-- +goose Down
DROP TABLE template_versions, templates;
