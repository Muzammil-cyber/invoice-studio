# Invoice Studio — Engineering Plan & Tech Stack

Status: **Approved, Phase 0 built** · Date: 2026-12-26

This document turns the product vision into engineering decisions. It records
what was decided, why, and what is deliberately out of scope.

---

## 1. Decisions log

| #   | Decision        | Choice                                                                                                                                                | Why                                                                         |
| --- | --------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------- |
| D1  | Repo shape      | Monorepo; backend and frontend in separate apps                                                                                                       | One clone, one CI, one Docker build                                         |
| D2  | Backend         | **Go + Gin + Huma v2**                                                                                                                                | Light self-hosting (~30 MB RAM); Huma generates OpenAPI 3.1 from Go structs |
| D3  | Frontend        | **Vite + React SPA** (TypeScript)                                                                                                                     | Builds to static files, served by the Go binary, so no second server        |
| D4  | PDF engine      | **Typst** (no Chromium)                                                                                                                               | ~40 MB single binary, 10–50 ms renders, real typesetting, multi-page tables |
| D5  | Preview         | **Server-rendered** Typst → SVG pages                                                                                                                 | Same code path as PDF, so preview always matches the download               |
| D6  | Source of truth | Backend owns schemas, calculations, rendering                                                                                                         | Frontend displays server results; types are generated, never hand-copied    |
| D7  | Tenancy         | **Single owner per install**                                                                                                                          | Simpler V1; business profiles give the needed separation                    |
| D8  | Database        | PostgreSQL (17+)                                                                                                                                      | Relational financial data, NUMERIC money, transactions                      |
| D9  | Imports         | **CSV only** (+ native template JSON)                                                                                                                 | No AI parsing, no OCR, no PDF/image design import                           |
| D10 | AI              | 2 adapters (**Anthropic**, **OpenAI-compatible**) chosen in env; 4 text-only features, each with its own switch; app-owned **skills** loaded per task | User stays in control; the app works fully with AI off                      |
| D11 | Deployment      | One app container + Postgres                                                                                                                          | Go binary embeds the web build and ships with the Typst binary and fonts    |

### Removed from the original vision

- PDF/PNG/SVG/HTML design import and "design reconstruction".
- AI document understanding (contract parsing, OCR, extraction).
- Multi-user workspaces and memberships (possible later; needs a migration).

---

## 2. Repository layout

```
invoice-studio/
├── apps/
│   ├── api/                      # Go module (Gin + Huma)
│   │   ├── cmd/invoice-studio/   # single binary: serve | migrate | backup | restore | openapi
│   │   ├── internal/
│   │   │   ├── platform/         # config, db (pgx), http, auth, storage, jobs, crypto, logging
│   │   │   ├── money/            # decimal, ISO-4217 precision, rounding rules
│   │   │   ├── business/         # business profiles
│   │   │   ├── clients/
│   │   │   ├── invoices/         # invoices, line items, numbering, snapshots, revisions
│   │   │   ├── payments/
│   │   │   ├── fx/               # currencies, rate providers, rate snapshots
│   │   │   ├── design/           # design spec schema, validation, templates, versions
│   │   │   ├── render/           # Typst runner: SVG preview, PDF, PNG (tests)
│   │   │   ├── ai/               # provider adapters + 4 feature services
│   │   │   ├── csvimport/        # column mapping, dry run, commit
│   │   │   ├── reports/
│   │   │   └── settings/
│   │   ├── db/
│   │   │   ├── migrations/       # goose SQL migrations (embedded)
│   │   │   └── queries/          # sqlc SQL → generated type-safe Go
│   │   └── typst/                # Typst component library (.typ), embedded
│   └── web/                      # Vite + React + TS
│       └── src/
│           ├── routes/           # TanStack Router (file-based)
│           ├── features/         # invoices, clients, design-studio, finance, ai, settings
│           ├── components/ui/    # shadcn/ui
│           └── lib/
├── packages/
│   └── api-client/               # GENERATED from OpenAPI (orval): types, Zod, TanStack Query hooks
├── (built-in templates live in apps/api/internal/design/templates/, samples in internal/document/samples/)
├── fonts/                        # bundled OFL-licensed fonts
├── deploy/
│   ├── Dockerfile
│   ├── docker-compose.yml
│   ├── docker-compose.vps.yml
│   └── examples/                 # nginx.conf, cloudflared config.yml
├── docs/
├── Makefile                      # dev tasks; scripts/fetch-typst.sh pins Typst by checksum
├── pnpm-workspace.yaml
└── LICENSE (MIT)
```

The OpenAPI contract is the seam between apps: `invoice-studio openapi > openapi.json`,
then `orval` regenerates `packages/api-client`. CI fails if the generated client is stale.

---

## 3. Backend stack (Go)

| Concern         | Choice                                                      | Notes                                                                                                         |
| --------------- | ----------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------- |
| Language        | Go (latest stable, pinned in `go.mod`)                      |                                                                                                               |
| HTTP            | Gin + **Huma v2** (`humagin` adapter)                       | Handlers are typed structs, so OpenAPI 3.1 and request validation are automatic                               |
| DB driver       | pgx v5                                                      |                                                                                                               |
| Queries         | **sqlc**                                                    | SQL first; generated type-safe Go; no ORM surprises in financial code                                         |
| Migrations      | **goose**, embedded in binary                               | `invoice-studio migrate up`; also runs on start (configurable)                                                |
| Money           | `shopspring/decimal` ↔ Postgres `NUMERIC`                   | Never float. Amounts are stored with a currency code                                                          |
| Background jobs | **River** (Postgres-backed queue)                           | FX refresh, backups, bulk PDF, no Redis                                                                       |
| Auth            | Owner account made in a first-run setup wizard              | argon2id passwords, server-side sessions in Postgres, HttpOnly/Secure/SameSite cookies, Origin check for CSRF |
| Storage         | `Storage` interface; local FS first                         | S3/MinIO adapter later                                                                                        |
| Config          | env vars (`caarlos0/env`)                                   | Documented reference generated from the struct                                                                |
| Logging         | `log/slog` (JSON in prod)                                   |                                                                                                               |
| AI SDKs         | `anthropic-sdk-go`, `openai-go`                             | Two adapters only. OpenAI-compatible covers OpenAI, OpenRouter, Ollama, LM Studio, vLLM and others            |
| Lint/test       | golangci-lint, `go test`, testcontainers-go (real Postgres) |                                                                                                               |

### API conventions

- REST under `/api/v1`, JSON, RFC 9457 problem-details errors (Huma default).
- Money in JSON is a **string** (`"950.00"`) plus a `currency` field, never a JSON number.
- Idempotency keys on payment and issue endpoints.
- Cursor pagination on list endpoints.

---

## 4. Frontend stack

| Concern      | Choice                                                         |
| ------------ | -------------------------------------------------------------- |
| Build        | Vite, React 19, TypeScript (strict)                            |
| Routing      | TanStack Router (file-based, type-safe search params)          |
| Server state | TanStack Query (hooks generated by orval)                      |
| Styling      | Tailwind CSS v4 + shadcn/ui                                    |
| Forms        | React Hook Form + Zod (Zod schemas **generated** from OpenAPI) |
| Tables       | TanStack Table                                                 |
| Charts       | Recharts (via shadcn charts)                                   |
| Drag/drop    | dnd-kit (section ordering in Design Studio)                    |
| Animation    | Motion                                                         |
| Lint/format  | Biome                                                          |
| Tests        | Vitest + Testing Library                                       |

In development Vite proxies `/api` to the Go server. In production `pnpm build`
output is embedded into the Go binary with `embed.FS` and served from `/`.

---

## 5. Rendering engine (Typst)

### Pipeline

```
Invoice snapshot (JSON) ─┐
                         ├─► Go render service ─► temp dir ─► typst compile ─► SVG pages / PDF / PNG
Design spec (JSON) ──────┘        writes: main.typ (fixed), data.json, design.json
```

- **No string interpolation of user data into Typst source.** `main.typ` is a fixed
  entrypoint that `import`s our component library and reads `data.json` and `design.json`
  through Typst's `json()`. User text is always data, never code, so Typst injection
  is impossible by construction.
- The Typst binary is pinned and bundled in the image. Renders run with `--ignore-system-fonts`
  and `--font-path /app/fonts` so output is identical on every machine.
- Each render is a subprocess with a timeout, a concurrency semaphore and its own temp dir.
- Outputs: `svg` (one file per page, for the canvas), `pdf` (download, stored for issued
  invoices), `png` (visual regression tests only).
- **Element bounding boxes for the canvas:** each component emits Typst `metadata` with
  its `here().position()`. The service runs `typst eval` (Typst 0.15 removed `query`) to return
  `{componentId, page, x, y, w, h}`, and the frontend draws selection/hover overlays on the SVG.
  _(Phase 0 spike: confirm start/end positions give reliable sizes.)_
- Preview requests are debounced (~250 ms). Results are cached by a hash of (spec + data).

### Design spec (versioned JSON, `specVersion: 1`)

```
DesignSpec
├── page:     size (A4 | Letter), margins, background, orientation
├── theme:    fonts (heading/body/mono from bundled set), colors (tokens), type scale, spacing scale, radius
├── variants?: optional { dark: color-token overrides }. Absent = one design shown in both app themes
├── layout:   ordered sections in a grid (columns, row placement), each = component ref
├── components[]: { id, type, variant, visible, props, style overrides }
│     types: header, logo, businessInfo, clientInfo, invoiceMeta, lineItems,
│            totals, paymentInstructions, notes, footer, text, divider, spacer, image
└── decorations[]: absolutely positioned non-flowing shapes/images (background layer)
```

- **Level A editing** (most users): theme tokens, component variants, visibility, order, spacing.
- **Level B editing**: grid placement, column spans, per-component style overrides, decorations.
- Flowing content (line items, notes) is never absolutely positioned. That keeps multi-page
  output correct.
- The backend validates the schema (Huma/JSON Schema) **and** runs semantic checks: contrast
  ratio, font availability, overflow warnings returned from the render.
- Templates are versioned. An issued invoice stores `template_version_id` **and** a frozen copy of the spec.
- Native template **export/import** = this JSON file, validated and code-free.

### Initial templates (structurally different)

Phase 3 ships 6: Minimal, Editorial (Swiss), Corporate, Technical, Luxury, Brutalist.
Creative and Elegant follow.

### Fonts (bundled, OFL/Apache)

Bricolage Grotesque, Crimson Pro, Geist Mono, IBM Plex Serif, Instrument Sans, Instrument Serif,
JetBrains Mono, Libre Baskerville, Lora, Outfit, Work Sans, Young Serif (all OFL, in `fonts/`).

---

## 6. Financial model & rules (to finalize in Phase 0)

- **Three currencies**, stored explicitly: invoice, settlement, reporting.
- Every amount column is `NUMERIC(20,4)` plus a `currency CHAR(3)`. Display precision comes
  from ISO-4217 minor units (JPY 0, USD 2, KWD 3).
- **Calculation (one Go package, server only):**
  - `line = round(qty × unit_price)` to currency minor units
  - `subtotal = Σ line`
  - `total = subtotal − discounts + taxes + charges`
  - `balance = total − Σ allocated payments`
  - Default rounding: half away from zero, per line. Tax mode (per line vs per invoice)
    is recorded on the invoice so old invoices never recompute differently.
- Records are separate and linked: **Invoice ≠ Payment ≠ Transaction ≠ Transfer ≠ Conversion**.
- FX snapshot on the invoice is immutable. Payments store their own rate and the actual
  settled amount. Fees are their own records.
- Issued invoices are immutable. Corrections go through void-and-replace or a revision,
  with an audit log entry.
- Invoice numbering: per business profile prefix plus a sequence. Allocated inside a
  transaction with a row lock, so it's gap-safe under concurrency.
- Archive, never hard-delete, records that financial data depends on.
- **FX rate providers** (adapter interface; manual entry always available):
  - Note: ECB-based sources (e.g. Frankfurter) **do not include PKR**. The default
    provider must cover PKR (e.g. an open exchange-rate API with broad coverage).
    The provider is configurable; rates are stored as dated snapshots with their source.

---

## 7. Data model (V1 + V1.5 tables)

| Domain           | Tables                                                                            |
| ---------------- | --------------------------------------------------------------------------------- |
| Identity         | `owner`, `sessions`                                                               |
| Business         | `business_profiles`, `clients`                                                    |
| Work (V1.5)      | `projects`, `contracts` (file attachments), `work_logs`                           |
| Invoicing        | `invoices`, `invoice_line_items`, `invoice_revisions`, `invoice_number_sequences` |
| Estimates (V1.5) | `estimates`, `estimate_line_items`                                                |
| Payments         | `payments`, `payment_allocations`                                                 |
| Finance (V1.5)   | `financial_accounts`, `transactions`, `transfers`                                 |
| FX               | `currencies`, `exchange_rates`, `currency_conversions` (V1.5)                     |
| Expenses (V1.5)  | `expenses`, `expense_attachments`                                                 |
| Design           | `templates`, `template_versions`                                                  |
| Documents        | `files`, `generated_documents`                                                    |
| Imports          | `csv_imports` (mapping, dry-run result, status)                                   |
| AI               | `ai_feature_settings`, `ai_generations` (audit log). Provider config is env-only  |
| System           | `audit_log`, `app_settings`, `backups`                                            |

The invoice and payment tables are designed in V1 so that V1.5 accounts, transfers and
conversions can link to them without migrating existing data.

---

## 8. AI layer

### Provider configuration (env only)

```
AI_PROVIDER=anthropic | openai-compatible | (unset = AI disabled)
AI_MODEL=<model id>
AI_API_KEY=<key>
AI_BASE_URL=<url>          # openai-compatible only, e.g. http://ollama:11434/v1
AI_MAX_TOKENS / AI_TIMEOUT # optional
```

- Exactly two adapters behind one Go interface: `anthropic` (official SDK) and
  `openai-compatible` (official `openai-go`, pointed at `AI_BASE_URL`).
- Keys live in env only, never in the DB or UI. **Settings → AI** shows a read-only
  status: provider, model, base URL host, a "test connection" result, and which skills are loaded.
- Settings has one switch per feature (stored in DB). Every feature is off when no provider is configured.

### Features (each has its own switch)

1. **Design generation**: prompt → `DesignSpec` via structured output (JSON Schema from Go
   structs). Validated, rendered as a preview, then applied or discarded. Variations: N specs side by side.
2. **Invoice writing**: notes → line-item descriptions. Quantities, rates and amounts are
   locked and checked after generation; any change is rejected.
3. **Follow-up drafts**: reminder/confirmation text to copy. Nothing is ever sent.
4. **Finance Q&A / reporting**: the model calls a fixed set of **read-only, typed tools**
   (e.g. `sum_payments(range, currency)`). No raw SQL. Answers show date range,
   currency and assumptions.

### Skills (app-owned, loaded per task)

- Skills are folders in the repo (`apps/api/ai/skills/<name>/SKILL.md` plus optional
  reference files). They're embedded in the binary and follow the Agent Skills
  layout (frontmatter `name` + `description`, then instructions).
- **Loaded by task, not all at once:** each feature declares the skills it needs. Design
  generation loads only design skills; finance Q&A loads only reporting skills. The text is
  added to the system prompt, so it works the same on **both adapters**. (Anthropic's native
  API skills need its code-execution container and wouldn't work on OpenAI-compatible
  models, so we don't depend on them.)
- Skills reference our real contracts: the `DesignSpec` schema, the bundled font list,
  the component registry and the finance tool definitions. That is what makes outputs valid.
- A skill set is versioned with the app and covered by evals (fixed prompts → schema-valid,
  rule-abiding outputs).
- **Approved skill set** (we write these; no writing skills, since invoice writing and follow-ups need no special guidance):
  - Design: `designspec-authoring` (always loaded for design), `invoice-design-principles`,
    `typography-pairing`, `color-and-contrast`, `design-styles-catalog`, `design-critique`.
  - Finance reporting: `finance-reporting-rules`, `finance-tools-usage`, `report-narration`.
  - Invoice writing and follow-up drafts run with a short system prompt and no skills.

### Guardrails

- **Context controls:** per feature, which data may be sent (e.g. client names yes/no).
  Requests are logged to `ai_generations` so you can see what was sent.
- No AI ever issues invoices, records payments or sends messages.

### Dev-time skills (building the product itself)

While designing the app UI and templates we use the installed Claude Code skills:
`design:design-system`, `design:accessibility-review`, `design:design-critique`,
`design:ux-copy`, `dataviz` (dashboard/report charts), `codebase-design` (module seams),
`engineering:architecture` (ADRs), `engineering:testing-strategy`.

Plus two vendored skills in `.claude/skills/` (from anthropics/skills, Apache-2.0; local only, git-ignored):

- `frontend-design`: app UI direction and each template's tokens, type scale and identity.
- `canvas-design`: defining each template's identity, and decorative **SVG** artwork for the
  `decorations[]` layer (Creative, Luxury, Brutalist). Never used for invoice content layout or at runtime.
  Decorations stay behind content, must not cover the content area at full strength, and must pass the contrast check.

---

## 9. CSV import

One generic flow: **Upload → map columns → dry run (row-level errors) → commit in one DB transaction**.
Targets: clients, bank statement transactions (V1.5), expenses (V1.5), historical invoices
(optional). Saved mappings per source (e.g. "Wise statement"). Size and row limits apply;
cells are treated as plain text (CSV formula injection is neutralized on export).

---

## 10. Deployment

- **One image** (multi-stage build): Go binary (with embedded web build + Typst library + migrations),
  pinned `typst` binary, fonts, `pg_dump`/`pg_restore` client. Target: under 120 MB.
- `docker-compose.yml`: `app` + `postgres`. Local mode binds to `127.0.0.1` only.
- Backups: scheduled River job → `pg_dump` + files tarball to the backup volume, with
  retention. `invoice-studio restore <file>` restores it, and CI tests the round trip.
- Docs: initial setup, env reference, upgrades/migrations, backup/restore,
  **nginx reverse proxy**, **Cloudflare Tunnel (cloudflared)**, AI provider setup, troubleshooting.

---

## 11. Testing strategy

| Area                  | How                                                                                                                                                                                                  |
| --------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Money & calculations  | Table-driven Go tests + property tests (rounding, partial/over-payment, cross-currency)                                                                                                              |
| Numbering concurrency | Parallel issue requests against real Postgres (testcontainers)                                                                                                                                       |
| API                   | Huma test client + real DB per test package                                                                                                                                                          |
| Rendering             | **Visual regression without a browser**: fixed fixtures → `typst compile --format png` → pixel diff against golden images. Every template × A4/Letter × {short, 30 lines, long text, missing fields} |
| AI                    | Mock providers; check that outputs are schema-valid and that locked fields are unchanged                                                                                                             |
| Frontend              | Vitest + Testing Library                                                                                                                                                                             |
| E2E                   | Playwright **dev/CI-only** (uses a browser in CI, never shipped). _Optional: we can skip it._                                                                                                        |
| Deploy                | CI boots compose, runs migrations, health check, backup → restore                                                                                                                                    |

---

## 12. Roadmap (revised)

| Phase                                | Scope                                                                                                                                                                                                                    | Est.   |
| ------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | ------ |
| **0 — Foundations & spikes**         | Financial rules doc · DesignSpec v1 schema · **Typst spike**: 3 templates, 30-line multi-page invoice, repeated table headers, fonts, SVG + bounding boxes via `eval` · Huma → OpenAPI → orval loop · repo, Makefile, CI | 1–2 wk |
| **1 — Platform**                     | Setup wizard + auth · app shell/navigation · Postgres + migrations · business profiles · clients · storage · Docker image                                                                                                | 2–3 wk |
| **2 — Invoicing**                    | Invoices + line items + calculations · multi-currency · draft/issue/void · numbering · snapshots · payments · PDF                                                                                                        | 2–3 wk |
| **3 — Design Studio**                | Template system + versions · 6 templates · live SVG canvas · Level A controls · Level B grid editing · template JSON export/import                                                                                       | 3–5 wk |
| **4 — AI**                           | Anthropic + OpenAI-compatible adapters · skills loader + authored skills + evals · settings status & toggles · design generation · invoice writing · follow-up drafts · finance Q&A                                      | 2–3 wk |
| **5 — International finance (V1.5)** | Accounts · transactions · transfers · conversions · fees/FX differences · dashboard                                                                                                                                      | 3–4 wk |
| **6 — Freelancer mgmt (V1.5)**       | Projects · contracts (attachments) · estimates · work logs · expenses · reports · CSV statement import · reconciliation                                                                                                  | 3–4 wk |
| **7 — Release**                      | Security review · regression suites · backup/restore · docs · v1.0                                                                                                                                                       | 2–3 wk |

---

## 13. Defaults chosen (change any before Phase 0 starts)

- Tooling: a **Makefile** runs tasks (`make dev`); Go tools are pinned with `go tool` in `go.mod`; Typst is pinned with SHA256 checksums in `scripts/fetch-typst.sh`.
- Node 26 LTS (24+ works), pnpm 12 workspaces (no Turborepo; there is only one JS app). pnpm 12 blocks dependency build scripts by default; only `esbuild` is approved.
- PostgreSQL 19 in compose (added in Phase 1).
- MIT license; GitHub Actions CI.
- First-run wizard instead of env-seeded credentials.
- Light + dark app UI. An invoice design **may** add a dark variant, but it doesn't have to: a design with only one variant is shown the same way in both app themes. PDFs always use the design's primary (print) variant unless the user picks another.

## Phase 0 notes (what changed while building)

- Typst 0.15 removed `typst query`; element positions come from `typst eval` over metadata markers.
- Documents can carry image assets (logos). Only plain file names with png/jpg/svg extensions, up
  to 5 MB, are written into a render's job folder; a logo pointing at a missing asset is dropped.
- `internal/imageutil.TrimPNG` crops transparent borders from logos so they fill their space.
  Phase 1 runs it on logo upload.
- The brand component shows the logo with the business name beside it; on colour bands the logo
  sits on a small paper-coloured tile so dark logos stay visible.
- AI coding-assistant files (`.claude/`, `CLAUDE.md`, `AGENTS.md`, Cursor and Copilot rules) are
  development-time only and git-ignored, including the vendored frontend-design and canvas-design
  skills. Invoice Studio's own runtime AI skills will live under `apps/api/` and are tracked.
- Browser tests use Playwright with its own headless Chromium (test-only, never shipped):
  `make e2e`. Install once with `pnpm --filter web exec playwright install --only-shell chromium`.
- Phase 1: business profiles (name, address, tax ID, payment details, logo) are edited in Settings.
  Logo uploads go through `imageutil.TrimPNG`. Design Studio previews use the active business
  profile in place of the sample business; client and line items stay sample data until Phase 2.
