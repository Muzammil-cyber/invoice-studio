-- +goose Up
-- Full data exports (Settings → Export): one row per export run. The ZIP
-- itself lives in DATA_DIR/exports and is deleted when the row is pruned.
CREATE TABLE data_exports (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    status      text NOT NULL CHECK (status IN ('queued', 'running', 'succeeded', 'failed', 'missing')),
    filename    text,
    size_bytes  bigint,
    table_count int,
    row_count   bigint,
    file_count  int,
    error       text,
    created_at  timestamptz NOT NULL DEFAULT now(),
    started_at  timestamptz,
    finished_at timestamptz
);
CREATE INDEX data_exports_created ON data_exports (created_at DESC);
-- Only one export may be queued or running at a time.
CREATE UNIQUE INDEX data_exports_one_active ON data_exports ((true)) WHERE status IN ('queued', 'running');

-- +goose Down
DROP TABLE data_exports;
