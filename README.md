# Invoice Studio

An open-source, self-hostable invoicing and finance workspace for freelancers. Design
beautiful invoices, manage international payments and currencies, and optionally use AI
to help, all on your own machine or server.

> **Status: Phase 0 (foundations).** The design engine works end to end: three
> structurally different templates, a live preview that matches the PDF exactly, and a
> first Design Studio. Invoicing, clients and payments come next. See
> [`docs/PLAN.md`](docs/PLAN.md).

## Stack

| Part       | Technology                                                                        |
| ---------- | --------------------------------------------------------------------------------- |
| API        | Go, Gin + Huma (OpenAPI 3.1 generated from code)                                  |
| Web app    | React, Vite, TanStack Router + Query, Tailwind CSS                                |
| API client | Generated from the OpenAPI document with Orval (types, hooks, Zod)                |
| Documents  | [Typst](https://typst.app), no browser engine: ~40 MB binary, 20–40 ms per render |
| Database   | PostgreSQL (from Phase 1)                                                         |

One binary serves both the API and the web app. One Docker image contains everything.

## Run it locally

Requirements: Go 1.27+, Node 24+ (26 recommended), pnpm 12.

```sh
make setup   # downloads the pinned Typst binary and fonts (checksum-verified), installs JS deps
make dev     # API on :8080, web app on http://localhost:5173
```

Or as a single binary:

```sh
make build
./apps/api/bin/invoice-studio serve     # http://127.0.0.1:8080
```

Or with Docker:

```sh
docker compose -f deploy/docker-compose.yml up --build   # http://127.0.0.1:8080
```

## Project layout

```
apps/api/                 Go API (single binary: serve | openapi | version)
  internal/money/         currencies, rounding, invoice calculation
  internal/design/        DesignSpec schema, validation, built-in templates
  internal/render/        Typst renderer: SVG preview, PDF, PNG
  internal/render/typst/  Typst component library (embedded in the binary)
  internal/document/      the prepared document model the renderer receives
  internal/httpapi/       HTTP routes
apps/web/                 React app
packages/api-client/      generated TypeScript client (do not edit by hand)
fonts/                    fonts.lock: the OFL fonts documents use (downloaded by make setup)
deploy/                   Dockerfile and Compose file
docs/                     plan, financial rules
```

## Common tasks

```sh
make test       # Go and web tests
make lint       # go vet + Biome
make gen        # regenerate the TypeScript client after changing the API
make help       # everything else
```

Template development: `scripts/render-dev.sh grid long png` renders a built-in template
with a sample invoice into `.out/`.

## Security model for documents

Templates and the Typst component library are fixed code embedded in the binary. User
content (client names, notes, line items) reaches Typst only as JSON data, never as Typst
source, so it cannot run as code. Renders run with a timeout, no network access and only
the bundled fonts.

## Licence

MIT. Bundled fonts are under the SIL Open Font License; see `fonts/`.
