# AI provider setup

AI in Invoice Studio is optional and **off** until you set `AI_PROVIDER`. With AI
off, every AI button, panel and setting is hidden and the rest of the app works the
same. Even with a provider set, each feature has its own switch in **Settings → AI**,
and new features start **off**.

Provider settings live only in environment variables. Keys are never stored in the
database, shown in the app, written to logs or included in error messages.

The code behind this page: `apps/api/internal/ai/config.go` (variables and checks),
`apps/api/internal/assistant/service.go` (features and privacy controls),
`apps/api/internal/assistant/log.go` (request log) and
`apps/api/internal/financetools` (finance tools).

## Variables

| Variable        | Default                                 | Meaning                                                                                                                                                                              |
| --------------- | --------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `AI_PROVIDER`   | unset (AI off)                          | `anthropic` or `openai-compatible`. Any other value stops the server at startup with an explanation.                                                                                 |
| `AI_MODEL`      | `claude-opus-5-5` for `anthropic`; none | The model name as the provider spells it. Required for `openai-compatible`.                                                                                                          |
| `AI_API_KEY`    | none                                    | The provider's key. Required for `anthropic`; optional for `openai-compatible` (local servers usually need none).                                                                    |
| `AI_BASE_URL`   | provider default for `anthropic`; none  | `openai-compatible`: required, e.g. `http://127.0.0.1:11434/v1`. Must be `http` or `https`; with an API key it must be `https` unless the host is `localhost` or a loopback address. |
| `AI_MAX_TOKENS` | `16000`                                 | Most tokens a single reply may use.                                                                                                                                                  |
| `AI_TIMEOUT`    | `120s`                                  | How long one request to the provider may take (a Go duration: `90s`, `3m`).                                                                                                          |
| `AI_ALLOW_MOCK` | unset                                   | Automated tests only, see [the mock provider](#the-mock-provider).                                                                                                                   |

The server checks the settings at startup and refuses to start with a message that
says what to fix, for example `AI_PROVIDER=openai-compatible needs AI_MODEL, the model
name your server expects`.

**Settings → AI** shows the provider, model, base URL host, timeout and token limit
(never the key) and has a **Test connection** button.

### Anthropic

```sh
AI_PROVIDER=anthropic
AI_API_KEY=sk-ant-...
# AI_MODEL=claude-opus-5-5   # the default
```

### OpenAI-compatible servers, including local models

`openai-compatible` speaks the Chat Completions API (`POST {AI_BASE_URL}/chat/completions`)
and asks for structured output with a JSON schema (`response_format: json_schema`,
strict). It works with hosted services that offer this API and with local servers
such as Ollama, llama.cpp's `llama-server`, LM Studio or vLLM.

```sh
# Ollama on the same machine
AI_PROVIDER=openai-compatible
AI_BASE_URL=http://127.0.0.1:11434/v1
AI_MODEL=qwen3:14b            # any model you have pulled

# Ollama in Docker Compose, next to the app
AI_BASE_URL=http://ollama:11434/v1
```

`http://ollama:11434` isn't loopback, so it works only without `AI_API_KEY`; put an
https proxy in front if your server needs a key.

What to expect from local models:

- The model must support JSON-schema structured output and, for **Finance
  questions**, tool calling. Models that can't do either return errors that the app
  shows as "the AI provider returned an unusable reply".
- Every answer is checked by the app the same way, whatever the model: amounts
  that don't match the data are thrown away or marked unverified, designs that fail
  validation are rejected. A weaker model gives fewer useful answers; it can't change
  your data.
- Raise `AI_TIMEOUT` for slow hardware.

## Features and what each one sends

Each feature has a switch in **Settings → AI**. Some also have privacy controls that
decide what is sent. Imported text (documents, notes, expense descriptions) is
wrapped as data, and the instructions tell the model to ignore anything inside it
that looks like an instruction.

| Feature                    | What is sent to the provider                                                                                                                                        | Privacy controls (default)                            |
| -------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------- |
| **Design generation**      | Your description; for changes and critiques, the design you're editing. Designs hold no client or money data.                                                       | Send the design you're editing (on)                   |
| **Invoice writing**        | Your notes, the draft's lines (with quantities and rates, which AI may not change); for "usual invoice", the wording of the client's last issued invoice.           | Send client names (off: "Client 1")                   |
| **Invoice review**         | The draft: lines, dates, currency, terms, notes.                                                                                                                    | Send client names (off)                               |
| **Follow-up drafts**       | The invoice's number, dates, amounts due and status. Nothing is ever sent to the client; you copy the text.                                                         | Send client names (off); send your business name (on) |
| **Finance questions**      | Your question, then only what the read-only tools return (see below).                                                                                               | Send client names (off)                               |
| **Document understanding** | The pasted text, or the text of a text PDF (up to 10 MB, 50 pages; at most 60,000 characters are sent). Scanned PDFs aren't supported and nothing is sent for them. | —                                                     |
| **Expense categorization** | For up to 50 uncategorized expenses: vendor and description, and (if allowed) amount, currency and date; plus the names of the categories you already use.          | Send amounts and dates (on)                           |

With **Send client names** off, client names are replaced by "Client 1", "Client 2"…
before anything is sent, including inside project names, transaction descriptions
and counterparties (a project named "Sample Corp website" is sent as "Client 1
website"). The names are put back only on your screen.

### What AI can't do

AI proposes; you decide. It never issues or sends invoices, never changes a rate,
amount, date or currency, and never saves anything by itself:

- **Invoice writing** changes only descriptions; the app rejects replies that change a
  quantity, rate or amount.
- **Document understanding** proposes terms, each with the passage it came from and
  whether that passage was found word for word. On a contract, **Read terms with AI**
  lets you tick which terms to save on the contract and/or a project (new or
  existing). Only ticked fields are saved, notes are added rather than replaced, and
  each saved field is written to the audit log (`contract.term_applied` or
  `project.term_applied`) with its old value, new value and source passage.
- **Expense categorization** suggests a category per expense, marking any category
  you don't already use as **New category**. You apply one row or the selected rows;
  only the category changes, and each change is audited (`expense.category_applied`).
  Amounts, dates and currencies come from the database, never from the model.

### Finance questions and the tools

Finance questions are answered only from fixed, read-only tools. The model can't run
queries of its own or see anything a tool doesn't return. The tools:

| Tool                                                                                                                            | Returns                                                                          |
| ------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------- |
| `list_clients`, `outstanding_balances`, `invoiced_totals`, `payments_received`, `top_clients`, `find_invoices`, `find_payments` | Clients, invoices, payments and unpaid balances per currency                     |
| `list_accounts`                                                                                                                 | Accounts with their balance on a date                                            |
| `account_transactions`                                                                                                          | Transactions, filtered by account, date range and kind, with per-currency totals |
| `transfers_and_conversions`                                                                                                     | Transfers between accounts and currency conversions, with rates and fees         |
| `fx_gains_losses`                                                                                                               | Realised FX gains and losses, totals and entries                                 |
| `fees`                                                                                                                          | Fees charged on payments, transfers and conversions                              |
| `expense_totals`                                                                                                                | Expense totals grouped by category, project, client, vendor or month             |
| `find_expenses`                                                                                                                 | Matching expenses                                                                |
| `projects_summary`                                                                                                              | Projects with rate, logged time, unbilled amount and expenses                    |
| `time_logged`                                                                                                                   | Logged time by project and day                                                   |

Rules the app enforces:

- **Per currency.** Every tool returns figures per currency, and each result says so.
  The model is told never to add amounts in different currencies together, and to
  quote a converted figure only when a tool returned it with its basis and rates (no
  tool does today).
- **Verified figures.** The answer lists each figure it quotes; a figure is marked
  verified only when it exactly matches an amount a tool returned. Others are shown
  as unverified.
- Every answer states the period, currencies and assumptions used, and which tools
  were called.

Run `GET /api/v1/ai/status` or open **Settings → AI** to see each feature's skills and
controls in your version; the exact tool list for your version is in
`apps/api/ai/skills/finance-tools-usage/SKILL.md`.

## The request log

Every request to the provider, successful or not, is written to the
`ai_generations` table and shown under **Recent AI requests** in **Settings → AI**: feature,
provider, model, what was sent (messages, tool calls and results; skills by name),
the reply, the outcome (`ok`, `invalid`, `rejected` or `error`), tokens and duration.
Keys are never part of a request, so they're never logged. The log is kept with
your data (and in backups); there is no automatic clean-up.

## The mock provider

`AI_PROVIDER=mock` is built in for automated tests: it never calls a model and
answers with canned, rule-abiding data. So that it can't be turned on by mistake,
the server refuses to start with it unless `AI_ALLOW_MOCK=1` is also set. The Go
tests and the Playwright config set both. Never use it for real work.

## Evals

Evals send fixed prompts to a real model and check the answers follow the rules:
valid designs, unchanged amounts, real excerpts, existing categories used where
they fit, injected instructions ignored, finance figures per currency and verified.
They're skipped by default because they need a model and cost tokens:

```sh
cd apps/api
AI_EVALS=1 AI_PROVIDER=anthropic AI_API_KEY=... go test ./internal/assistant -run Eval -v
AI_EVALS=1 AI_PROVIDER=openai-compatible AI_BASE_URL=http://127.0.0.1:11434/v1 AI_MODEL=... \
  go test ./internal/assistant -run Eval -v
```

They need Docker (for a throwaway Postgres) like the other tests.
