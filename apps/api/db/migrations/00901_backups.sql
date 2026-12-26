-- +goose Up
-- One row per backup run (scheduled, "Back up now" and the CLI), so Settings →
-- Backups can list outcomes. The archive itself lives in BACKUP_DIR.
CREATE TABLE backups (
    id                uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    status            text NOT NULL CHECK (status IN ('queued', 'running', 'succeeded', 'failed', 'missing')),
    trigger           text NOT NULL CHECK (trigger IN ('scheduled', 'manual', 'cli')),
    filename          text,
    size_bytes        bigint,
    app_version       text,
    migration_version bigint,
    file_count        int,
    error             text,
    created_at        timestamptz NOT NULL DEFAULT now(),
    started_at        timestamptz,
    finished_at       timestamptz
);
CREATE INDEX backups_created ON backups (created_at DESC);
-- Only one backup may be queued or running at a time.
CREATE UNIQUE INDEX backups_one_active ON backups ((true)) WHERE status IN ('queued', 'running');

-- +goose Down
DROP TABLE backups;
