# Changelog

All notable changes are listed here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and the project uses
[Semantic Versioning](https://semver.org/).

## [1.0.0] - Unreleased

The first release.

### Invoicing

- Invoice drafts with autosave, taxes before or after discount, discounts and extra charges.
- Issue with gap-free numbering (your own format and prefix, per business profile), void and replace.
- PDF download and a live preview rendered by the same code, so the two always match.
- Payments: partial, split and over-payment, with client credit.
- Estimates that become invoices (draft estimates that were never sent can be deleted); time entries and
  expenses (with receipts) that bill onto invoices, and unbilling removes their line from the draft.
- Recurring schedules (weekly, monthly, quarterly, yearly, or every N days, weeks, months or years, such
  as every 4 weeks) that create drafts for you to review; they
  never issue or send anything.
- A project can be billed from its own form: unbilled hours or a fixed amount, on any cadence, with its
  contract file attached at the same time. It can be invoiced from any business profile, and billing
  stops at the project's end date. A project or client with no work or money records can be deleted.
- The dashboard shows expected income: what the schedules will invoice in the next 12 months, totalled in your reporting currency.
- A failed AI request says why, including an empty balance, instead of showing a 502 error. A guide at /guide shows where each detail is entered once.

### Design Studio

- Six built-in invoice designs, each with a different structure, plus A4 and US Letter.
- Live canvas with element selection; style controls (colours, fonts, spacing) and layout controls
  (reorder, resize, remove or add parts); decorative shapes.
- Saved designs with version history and restore; design files can be exported and imported.
- A neutral, fictional sample business in previews and test fixtures.

### Clients, projects and work

- Business profiles with logo, tax ID label and payment details; clients with CSV import.
- Projects, contracts, estimates (with their own number format per profile), time tracking and expenses
  (editable until they are on an invoice).

### International finance

- Accounts (bank, wallet, cash, card), transactions, transfers and currency conversions.
- Settlements that record where a payment landed, possibly in another currency, and can be moved to
  another account.
- Payment details are kept on the account. A business profile picks the account it is paid into, and
  recorded payments go there unless another is chosen.
- Exchange rates from a free keyless provider, an alternative provider, or entered by hand;
  FX gains and losses, refreshed daily; a reporting currency with a saved conversion basis; a dashboard
  that states its basis and lists every rate used.
- Reports (income and expenses, operating surplus, by client and project, FX, fees, aging) with CSV.
- Bank-statement CSV import with column mapping and duplicate detection; reconciliation you confirm;
  expenses linked to the transactions that paid them. Voiding a payment voids where it landed.

### AI (optional)

- Anthropic and OpenAI-compatible providers, including local models. Off unless configured.
- Design generation, changes and critique; invoice line wording and "prepare my usual invoice";
  invoice review; follow-up drafts; finance questions answered with read-only tools; contract
  terms proposed from pasted text or digital PDFs and applied to contracts and projects field by field;
  expense category suggestions.
- Each feature has its own switch and a request log in Settings → AI. The AI proposes; you decide.

### Running it

- A single Go binary with the web app embedded; Typst renders documents, with no browser engine.
- One Docker image (the app, Typst, fonts, `pg_dump` and `pg_restore`) and Compose files for
  local use and for a server, with nginx and Cloudflare Tunnel examples.
- Setup wizard, single owner, sessions, `reset-password` command, trusted proxy support.
- Scheduled and on-demand backups with retention, download from Settings → Backups, and
  `invoice-studio restore`; a CI smoke test covers the backup and restore round trip.
- Background jobs on PostgreSQL (River); no Redis.
- Full data export (CSV and JSON for every table, plus your files, with a manifest), and CSV downloads
  on the main lists. No lock-in.
- Security: deny-by-default API, same-origin checks, a Content-Security-Policy, login rate limits,
  uploads checked by content.
- Guides for setup, environment, upgrades, backup and restore, proxies, AI providers,
  financial rules and troubleshooting.

[1.0.0]: https://github.com/<you>/invoice-studio/releases/tag/v1.0.0
