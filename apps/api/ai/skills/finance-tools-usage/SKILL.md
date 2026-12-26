---
name: finance-tools-usage
description: Which Invoice Studio finance tool answers which question (invoices, payments, accounts, transactions, transfers, FX, fees, expenses, projects, time), how to fill their inputs (dates, currency, client and project labels, limits), and how to combine calls efficiently.
---

# Using the finance tools

All tools are read-only lookups over invoices, payments, accounts, money movement, expenses,
projects and time. Inputs are typed; every field must be present, with an empty string (or 0, or
false) meaning "not set". Dates are `YYYY-MM-DD`; currencies are ISO codes (`USD`, `EUR`, `GBP`,
`JPY`…).

## Which tool for which question

| Question | Tool | Notes |
| --- | --- | --- |
| "How much am I owed?", "What's outstanding?", "How much is overdue?" | `outstanding_balances` | As of today; per currency; includes overdue amount and counts |
| "How much did I get paid in March?", "income this year" | `payments_received` | By date received; voided excluded; shows applied vs client credit |
| "How much did I invoice last quarter?" | `invoiced_totals` | Issued invoices by issue date, with paid and balance |
| "Who are my biggest clients?", "who paid most this year" | `top_clients` | Needs one currency; measure `invoiced` or `paid`; call once per currency |
| "Which invoices are overdue?", "show unpaid invoices for Client 2", "find INV-2027-004" | `find_invoices` | status `overdue`/`unpaid`/`paid`/`draft`/`issued`/`void` or empty; `daysOverdue` included |
| "List payments from Client 3", "payments in EUR this month" | `find_payments` | Newest first |
| "Which clients do I have?", or to get the exact client label | `list_clients` | Use the label exactly in `client` inputs |
| "How much is in my accounts?", "balance of my EUR wallet on 30 June" | `list_accounts` | Balance per account in its own currency, as of `asOf`; `balanceTotalsCurrency` adds same-currency accounts only |
| "What went out of my bank account in May?", "deposits this quarter" | `account_transactions` | Totals per currency and kind, plus the newest rows; filter by `account` (name as listed) and `kind` |
| "Did I move money between accounts?", "what rate did I get converting to EUR?" | `transfers_and_conversions` | Moves of the owner's own money, never income or spending; `rate` is the recorded actual rate |
| "Did I gain or lose on exchange rates?" | `fx_gains_losses` | Per settlement currency; set `entries` for each payment's actual vs market rate |
| "How much did I pay in fees?" | `fees` | Per currency and what the fee was charged on (payment, transfer, conversion, other) |
| "What did I spend on software this year?", "expenses by project/client/month" | `expense_totals` | `groupBy` category, project, client, month or vendor; per currency |
| "Show my travel expenses", "which expenses have no category?" | `find_expenses` | Individual expenses; `uncategorized` true for those without a category |
| "How are my projects doing?", "what's the rate on Project X?", or to get the exact project label | `projects_summary` | Rate, terms and dates, plus work and expenses in the date range; use the project label exactly in `project` inputs |
| "How many hours did I log in March?", "time on Project X" | `time_logged` | Per project, unit and currency; `quantityPerUnit` adds the same unit only |

## Filling inputs

- Turn relative periods into dates using today's date from the task. "Last month" in
  February 2027 → `from` 2027-01-01, `to` 2027-01-31. "This year" → 1 January to today.
- Leave `currency` empty to see every currency, then report each separately. Set it when the
  owner names a currency.
- `client` must match `list_clients` exactly (labels such as "Client 4" when names are hidden).
  If the owner names a client you can't match, call `list_clients` and ask them to pick, rather
  than guessing.
- `limit`: 0 uses the default (5 for top clients, 20 for lists). Raise it only when the owner
  asks for "all"; results with `truncated: true` have more rows than shown — say so.
- `project` must match `projects_summary` exactly, and `account` must match `list_accounts`.
  Project names that contain a client's name show that client's label instead when names are hidden.
- `top_clients` needs a currency. If invoices exist in several currencies, call it once per
  currency (find them first with `invoiced_totals` or `outstanding_balances`).

## Efficiency

- Use the fewest calls that answer the question: totals tools for totals, list tools only when
  the owner wants individual invoices or payments.
- You may call several tools in one turn when they're independent.
- If a tool returns an error, read it: it says how to fix the input. Retry once with corrected
  input; don't loop.
- Stop calling tools once you have the figures, then give the final answer in the output format.

## Reading results

- Every result echoes its `dateRange`/`asOf` and a `basis` sentence: use them for the answer's
  period and assumptions.
- Amounts are strings already rounded to the currency's minor units. Quote them exactly; add
  thousands separators only in prose if you like, never change digits.
