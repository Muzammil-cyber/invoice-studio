-- +goose Up
-- Where a draft's line or charge came from, so taking work or an expense off a
-- draft can also remove (or recalculate) the line it produced. Empty means the
-- line was typed in. Values (set by internal/work, carried through draft edits):
--   work_log:<uuid>                          one line per time entry
--   work_group:<project uuid>:<unit>:<rate>  time entries grouped per project, unit and rate
--   expense:<uuid>                           an expense billed as a line or a charge
-- Duplicating an invoice or a recurring schedule never copies a source.
ALTER TABLE invoice_line_items ADD COLUMN source text NOT NULL DEFAULT '';
ALTER TABLE invoice_charges ADD COLUMN source text NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE invoice_line_items DROP COLUMN source;
ALTER TABLE invoice_charges DROP COLUMN source;
