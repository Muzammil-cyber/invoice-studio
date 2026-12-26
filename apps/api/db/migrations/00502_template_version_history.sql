-- +goose Up
-- Version history: restoring an old version adds a new version with the old
-- design, so history is never rewritten. restored_from records which version
-- it came from; source says how the version was made.
ALTER TABLE template_versions
    ADD COLUMN restored_from integer CHECK (restored_from > 0),
    ADD COLUMN source text NOT NULL DEFAULT 'save' CHECK (source IN ('save', 'import', 'restore'));

-- +goose Down
ALTER TABLE template_versions DROP COLUMN restored_from, DROP COLUMN source;
