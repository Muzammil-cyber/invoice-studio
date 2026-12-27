# Invoice Studio

An open-source, self-hostable invoicing and finance workspace for freelancers. Design
invoices that look the way you want, get paid in any currency, see where the money
landed, and optionally let AI help with the writing, all on your own machine or server.
Your data stays in your own PostgreSQL database.

**What it is:** a single-owner workspace for invoicing, clients, projects, time,
expenses, payments across currencies, and simple freelancer finances.

**What it is not:** an ERP, a bank, a payment processor, a payroll system or a tax-filing
system. It does not move money, collect card payments, run payroll, or file returns. It
records and reports what you tell it, and the figures are a bookkeeping aid, not tax advice.
No country is assumed: currencies, tax labels and invoice numbering are all yours to set.

<!-- Screenshots: add images under docs/screenshots/ and link them here.
     Suggested set: dashboard, invoice editor, Design Studio, Money & accounts. -->

## Screenshots

_Coming soon._

## Features

**Invoicing**

- Drafts with autosave; taxes before or after discount, discounts, extra charges
- Gap-free invoice numbers with your own format and prefix, per business profile
- Issue, void and replace; PDF download; a live preview that matches the PDF exactly
- Payments: partial, split and over-payment, with client credit
- Estimates that turn into invoices; time and expenses that bill onto invoices
- Recurring schedules (including custom ones such as every 4 weeks) that prepare drafts for you
  to review; nothing is issued automatically

**Design Studio**

- Six built-in invoice designs, a live canvas, colour, type and layout controls, shapes
- Save your own designs with version history and restore; export and import design files
- Optional AI design generation, changes and critique (proposals only, never applied silently)

**Clients, projects and work**

- Clients with CSV import; projects, contracts, estimates
- Time tracking and expenses with receipts, billed straight onto an invoice

**International finance**

- Accounts (bank, wallet, cash, card), transactions, transfers, currency conversions
- "Where it landed" settlements, so a payment in one currency can arrive in another
- Exchange rates from a free provider or entered by hand, FX gains and losses, a
  reporting currency, and a dashboard that says which conversion basis it uses
- Reports with CSV downloads; bank-statement CSV import and reconciliation

**AI (optional, off by default)**

- Anthropic or any OpenAI-compatible server, including local models
- Invoice line wording, invoice review, follow-up drafts, finance questions answered with
  read-only tools, contract terms proposed from text or digital PDFs, expense categories
- Text only, every feature has its own switch, nothing is saved or sent without your say

**Running it**

- One Go binary with the web app built in, plus Typst for PDFs (no browser engine)
- Single owner per install, with several business profiles
- Scheduled and on-demand backups, CLI restore, background jobs on PostgreSQL (no Redis)
- Full data export (CSV and JSON plus your files): your data is never locked in
- Light and dark app themes

## Quick start

You need Docker with Compose v2.

```sh
git clone https://github.com/<you>/invoice-studio.git   # or download the source
cd invoice-studio
docker compose -f deploy/docker-compose.yml up --build -d
```

Open <http://127.0.0.1:8080>. The first visit runs the setup wizard: your name, email and
password, then your business name and default currency. That creates the one owner
account. This file binds to `127.0.0.1` only; for a server use
`deploy/docker-compose.vps.yml` and read the [setup guide](docs/setup.md).

Without Docker, from source (Go 1.27+, Node 24+, pnpm 12, a PostgreSQL 19 database):

```sh
make setup   # pinned Typst binary and fonts (checksum-verified), JS dependencies
make dev     # database in Docker, API on :8080, web app on http://localhost:5173
```

## Documentation

| Guide                                            | What it covers                                     |
| ------------------------------------------------ | -------------------------------------------------- |
| [Initial setup](docs/setup.md)                   | First run on your computer or a server             |
| [Environment reference](docs/environment.md)     | Every setting and its default                      |
| [Upgrades and migrations](docs/upgrades.md)      | Updating safely                                    |
| [Backup and restore](docs/backup-restore.md)     | Scheduled backups, downloads, restoring            |
| [nginx reverse proxy](docs/nginx.md)             | HTTPS in front of the app                          |
| [Cloudflare Tunnel](docs/cloudflare-tunnel.md)   | Publish without opening a port                     |
| [AI providers](docs/ai-providers.md)             | Anthropic, OpenAI-compatible and local models      |
| [Financial rules](docs/financial-rules.md)       | How money, currencies and rounding behave          |
| [Data export](docs/data-export.md)               | The export archive and its file format             |
| [Templates](docs/templates.md)                   | The built-in designs and the design format         |
| [Forgotten password](docs/forgotten-password.md) | Resetting the owner password from the command line |
| [Troubleshooting](docs/troubleshooting.md)       | Common start-up, proxy, backup and render problems |
| [Engineering plan](docs/PLAN.md)                 | Decisions, architecture and roadmap                |

Also: [CHANGELOG](CHANGELOG.md) · [CONTRIBUTING](CONTRIBUTING.md) · [SECURITY](SECURITY.md)

## Stack

| Part       | Technology                                                                        |
| ---------- | --------------------------------------------------------------------------------- |
| API        | Go, Gin + Huma (OpenAPI 3.1 generated from code)                                  |
| Web app    | React, Vite, TanStack Router + Query, Tailwind CSS                                |
| API client | Generated from the OpenAPI document with Orval (types, hooks, Zod)                |
| Documents  | [Typst](https://typst.app), no browser engine: a single binary, 20–40 ms a render |
| Database   | PostgreSQL 19, with River for background jobs                                     |

One binary serves both the API and the web app. One Docker image contains everything.

## Project layout

```
apps/api/                 Go API (single binary: serve | migrate | backup | restore | reset-password | openapi | version)
  internal/money/         currencies, rounding, invoice calculation
  internal/design/        DesignSpec schema, validation, built-in templates
  internal/render/        Typst renderer: SVG preview, PDF, PNG
  internal/document/      the prepared document model the renderer receives
  internal/httpapi/       HTTP routes
  db/migrations/          SQL migrations (embedded)
apps/web/                 React app
packages/api-client/      generated TypeScript client (do not edit by hand)
fonts/                    fonts.lock: the OFL fonts documents use (downloaded by make setup)
deploy/                   Dockerfile, Compose files, nginx and Cloudflare Tunnel examples
docs/                     guides, financial rules, engineering plan
```

## Security model for documents

Templates and the Typst component library are fixed code embedded in the binary. User
content (client names, notes, line items) reaches Typst only as JSON data, never as Typst
source, so it cannot run as code. Renders run with a timeout, no network access and only
the bundled fonts. To report a vulnerability, see [SECURITY.md](SECURITY.md).

## Licence

MIT. Bundled fonts are under the SIL Open Font License; see `fonts/`.
