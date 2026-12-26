# Contributing

Thanks for helping. Invoice Studio is MIT-licensed, and issues and pull requests are welcome.
For anything bigger than a small fix, open an issue first so we can agree on the approach.

## Ground rules

- No real personal data anywhere: samples, fixtures, tests, docs and screenshots use clearly
  fictional businesses and people (for example "Northwind Studio", `hello@example.com`).
- No country, bank or employer is a default. Currencies, tax labels and formats are the user's choice.
- The backend owns calculations, schemas and rendering; the web app shows what the server says.
- Use the latest stable versions of anything you add, checked on the package registry, and
  prefer adding nothing.

## Development setup

Requirements: Go 1.27+, Node 24+ (26 recommended), pnpm 12, Docker (for PostgreSQL).

```sh
make setup   # pinned Typst and fonts (checksum-verified), JS dependencies, Playwright's Chromium
make dev     # PostgreSQL in Docker, API on :8080, web app on http://localhost:5173
```

`make help` lists every task. Settings are environment variables; `.env.example` shows all of
them and `docs/environment.md` explains them.

## Checks before you open a pull request

```sh
make lint        # go vet + Biome
make typecheck   # TypeScript
make test        # Go and web tests (Go tests use a real PostgreSQL via testcontainers)
make e2e         # builds the binary, then Playwright browser tests
```

Also run `gofmt -l .` in `apps/api` (it should print nothing) and `make gen-check`. CI runs all of it.
Browser tests need a database; set `E2E_DATABASE_URL` and `E2E_PORT` to use your own (see
`apps/web/playwright.config.ts`).

## Database migrations

SQL migrations live in `apps/api/db/migrations` (goose, embedded in the binary). Each feature area
has its own number range so branches rarely collide:

| Range   | Area                                  |
| ------- | ------------------------------------- |
| `00001` | Initial schema (platform, invoicing)  |
| `005xx` | Design Studio: templates and versions |
| `006xx` | Finance: accounts, FX, transactions   |
| `007xx` | AI: settings and request log          |
| `008xx` | Work: projects, time, expenses        |
| `009xx` | Backups                               |

Pick the next free number in your area (a new area takes the next free hundred). Never edit a
migration that has been released; add a new one. After changing a schema or the queries in
`apps/api/db/queries`, run `cd apps/api && go tool sqlc generate`.

## Generated files

Do not edit these by hand; regenerate and commit them with your change:

| What                                             | Regenerate with                                                | Check               |
| ------------------------------------------------ | -------------------------------------------------------------- | ------------------- |
| `apps/api/internal/db/dbq/`                      | `cd apps/api && go tool sqlc generate`                         | `go tool sqlc diff` |
| `packages/api-client/` (from the API)            | `make gen` (`pnpm gen:api`)                                    | `make gen-check`    |
| `apps/web/src/routeTree.gen.ts`                  | `pnpm dev:web` or a web build                                  | git diff            |
| `apps/api/internal/render/testdata/golden/*.png` | `cd apps/api && go test ./internal/render -run Golden -update` | look at the images  |

Golden images are the visual regression tests for every template. After `-update`, open the
changed PNGs and confirm they look right before committing them.

## Style

- Go: `gofmt`, `go vet` and golangci-lint clean; small packages under `internal/`.
- TypeScript: Biome (`pnpm lint`, `pnpm format`), Tailwind 4, and the shared controls in
  `apps/web/src/components/ui`.
- Write error messages and UI copy in plain language that says what to do next.
- Add or update tests with the change. Browser tests live in `apps/web/e2e`.

## Commits and pull requests

Keep commits focused with a clear message. Describe what changed and why in the pull request,
and note anything a reviewer should look at (a migration, a changed golden image, a new setting).

## Security

Report vulnerabilities privately, as described in [SECURITY.md](SECURITY.md).
