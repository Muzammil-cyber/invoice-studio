# Data export

Invoice Studio never locks your data in. **Settings → Export → Export everything**
builds one ZIP with every record you own, in open formats, plus every stored
file. List pages (Invoices, Clients, Payments, Expenses, Time) also have an
**Export CSV** button for just the rows the list shows.

## Full export

The export runs as a background job, so a large workspace doesn't block the
app. The page refreshes until the ZIP is ready, then shows a **Download** link.
The latest 3 finished exports are kept on the server under
`$DATA_DIR/exports/`; older ones are deleted. Only one export runs at a time.
Every request, completion, failure and download is written to the audit log.

All tables are read from one database snapshot, so the files agree with each
other even if you keep working while the export runs. The ZIP is written to
disk as it is produced (never built in memory) and renamed into place only
when complete.

### Layout

```
invoice-studio-export-20270105T093000Z.zip
├── README.md            what is in the archive, every table and field, in plain language
├── manifest.json        the same, machine-readable (see below)
├── json/<table>.json    one file per table: an array of objects
├── csv/<table>.csv      one file per table: header row + one row per record
└── files/<file id>/<file name>   logos, receipts, contract files, issued invoice PDFs
```

### Conventions

| What              | Format                                                                                                                                                                                 |
| ----------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Encoding          | UTF-8 everywhere                                                                                                                                                                       |
| Field names       | The database column names (`snake_case`). They are stable: renaming or removing one bumps `formatVersion`. New tables and columns may appear without a bump.                           |
| Money, quantities | Decimal strings, e.g. `"950.00"`, `"1500.125"`. Never floating-point numbers.                                                                                                          |
| Dates             | `YYYY-MM-DD`                                                                                                                                                                           |
| Timestamps        | RFC 3339 in UTC, e.g. `2027-01-05T09:30:00.000000Z`                                                                                                                                    |
| Null              | `null` in JSON, an empty cell in CSV                                                                                                                                                   |
| JSON columns      | Frozen invoice snapshots, design specs and similar columns are embedded as JSON objects in `.json` files and as JSON text in `.csv` files                                              |
| Order             | Rows are ordered by primary key                                                                                                                                                        |
| CSV safety        | Text cells that start with `=`, `+`, `-`, `@`, a tab or a carriage return are prefixed with `'` so spreadsheet apps don't run them as formulas. The `.json` files hold the exact text. |

### manifest.json

```json
{
  "format": "invoice-studio-export",
  "formatVersion": 1,
  "appVersion": "1.0.0",
  "migrationVersion": 10304,
  "createdAt": "2027-01-05T09:30:00Z",
  "conventions": { "decimal": "…", "date": "…" },
  "entities": [
    {
      "name": "invoices",
      "description": "Invoices: drafts, issued and void, with frozen business and client snapshots.",
      "json": "json/invoices.json",
      "csv": "csv/invoices.csv",
      "rows": 42,
      "fields": [
        { "name": "id", "type": "uuid", "nullable": false },
        { "name": "client_id", "type": "uuid", "nullable": false, "references": "clients.id" },
        { "name": "total", "type": "decimal", "nullable": false }
      ]
    }
  ],
  "files": [
    {
      "path": "files/2c1f…/logo.png",
      "fileId": "2c1f…",
      "kind": "logo",
      "filename": "logo.png",
      "contentType": "image/png",
      "sizeBytes": 18234,
      "sha256": "…"
    }
  ],
  "excluded": [{ "table": "sessions", "reason": "sign-in session tokens (secret)" }]
}
```

Field `type` is one of `uuid`, `text`, `integer`, `decimal`, `boolean`, `date`,
`timestamp` or `json`. A file whose bytes were not found in storage is listed
with `"missing": true` and has no entry under `files/`.

### What is included

Everything you own: the owner account's name and email, settings, business
profiles, clients, invoices with their lines, taxes, charges and frozen
snapshots, number sequences, generated (issued) PDFs, payments and allocations,
credits, templates and their versions, projects, contracts and contract files,
estimates with lines, taxes and charges, time entries, expenses and receipts,
financial accounts, transactions, transfers, currency conversions, settlements,
FX rates and differences, recurring schedules and their runs, AI feature
settings, the AI request log (metadata only) and the audit log.

### What is never included

- The password hash, sign-in sessions and their tokens, idempotency keys.
- AI request and response bodies (only the metadata: feature, model, tokens,
  status, timing). API keys are never stored in the database at all.
- Internal storage paths of files (`files.storage_key`); the file itself is in
  `files/`.
- Operational history about the server: backup runs, export runs, job queue
  tables and migration bookkeeping.

`manifest.json` lists every excluded table with the reason.

## List CSV exports

Each list's **Export CSV** button downloads the rows matching the list's current
filters (status, client, search, dates, billed/unbilled), all of them rather than
just the loaded page. The columns are the ones the list shows plus IDs, with the
same conventions as above (decimal strings, ISO dates, formula-safe cells).

| Page     | Endpoint                           | Filters                                                                 |
| -------- | ---------------------------------- | ----------------------------------------------------------------------- |
| Invoices | `GET /api/v1/exports/invoices.csv` | `status`, `client`, `businessProfile`, `issuedFrom`, `issuedTo`, `q`    |
| Clients  | `GET /api/v1/exports/clients.csv`  | `q`, `archived`                                                         |
| Payments | `GET /api/v1/exports/payments.csv` | `clientId`, `currency`, `from`, `to`, `includeVoided`                   |
| Expenses | `GET /api/v1/exports/expenses.csv` | `project`, `client`, `invoice`, `from`, `to`, `category`, `billed`, `q` |
| Time     | `GET /api/v1/exports/time.csv`     | `project`, `client`, `invoice`, `from`, `to`, `billed`                  |

## API

| Method and path                     | What it does                                        |
| ----------------------------------- | --------------------------------------------------- |
| `GET /api/v1/exports`               | Recent exports, newest first, and the retention     |
| `POST /api/v1/exports`              | Start a full export (202; 409 while one is running) |
| `GET /api/v1/exports/{id}/download` | Download a finished export (`application/zip`)      |

## For developers: adding a table

Every table in the database must be either exported or deliberately excluded.
When a migration adds a table, add it to `export.Registry` in
`apps/api/internal/export/registry.go` (with a description, and any secret
columns in `Omit`), or to `export.Excluded` with a reason. The test
`TestFullExportHasEveryTableAndFileAndNoSecrets` fails until you do.
