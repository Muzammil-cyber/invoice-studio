# Financial rules

Status: **V1 rules, implemented in `apps/api/internal/money`.** Every calculation in
Invoice Studio goes through that package. The frontend and the renderer only display
results; they never calculate amounts.

## Money representation

- Amounts are decimals (`shopspring/decimal` in Go, `NUMERIC` in PostgreSQL), never floats.
- Every amount travels with an ISO 4217 currency code.
- In the API, amounts are JSON **strings** (`"950.00"`), never JSON numbers.
- Precision comes from the currency's minor units: JPY and KRW 0, most currencies 2,
  KWD, BHD and OMR 3.

## Rounding

- **Half away from zero** to the currency's minor units (2.675 → 2.68, −0.005 → −0.01).
- Rounding happens at the steps marked `round()` below, never only at the end.
  Rounding each line first means the printed lines always add up to the printed subtotal.

## Invoice calculation

```
line      = round(quantity × unitPrice)          for each line item
subtotal  = Σ line
discount  = round(subtotal × percent / 100)       or a fixed amount
taxBase   = subtotal − discount                   tax after discount (default)
          | subtotal                              tax before discount (chosen per invoice)
tax_i     = round(taxBase × rate_i / 100)         for each tax, on the whole invoice
total     = subtotal − discount + Σ tax_i + Σ charges
balance   = total − Σ payment allocations         never below 0
```

Validation:

| Rule                                              | Why                                                                                |
| ------------------------------------------------- | ---------------------------------------------------------------------------------- |
| Quantity must be greater than 0                   | A zero or negative line is a mistake or a credit; credits get their own flow later |
| Unit price cannot be negative                     | As above                                                                           |
| Percent discount 0–100; fixed discount ≤ subtotal | A discount can't make an invoice negative                                          |
| Tax rates 0–100                                   |                                                                                    |
| Charges cannot be negative                        | Use a discount instead                                                             |
| Payment allocations must be greater than 0        |                                                                                    |
| Allocations cannot exceed the total               | An overpayment stays on the payment as client credit (see below)                   |

Charges (courier, bank fees passed on) are **not taxed** in V1.

### Taxes

Taxes apply to the whole invoice. An invoice can have **no tax**, one tax, or several
(e.g. sales tax and a withholding line). Each invoice records whether its taxes are charged
**after the discount** (the default) or **before** it.

### Overpayments and client credit

A payment is applied to invoices through **allocations**. An allocation can never take an
invoice past its total, so an invoice's balance is never negative. If a client pays more than
they owe, the rest stays on the payment, unallocated: that is the client's **credit** in that
currency. Credit can later be allocated to another invoice in the same currency.

Example: INV-001 is $950 and the client pays $1,000. $950 is allocated to INV-001 (paid in
full), and $50 remains as credit. INV-002 for $600 can then take that $50, leaving $550 due.

Credit is never a separate stored balance: it is always _payments − allocations_, so it cannot
drift from the payment records.

## Decisions recorded on each issued invoice

An issued invoice stores the rules it was calculated with, so it never changes when
defaults change later:

- rounding mode (`half_away_from_zero`),
- tax mode (`per_invoice` in V1; `per_line` may be added later) and tax base (`after_discount` or `before_discount`),
- currency and its minor units,
- every calculated amount (lines, subtotal, discount, taxes, total).

## Separate records

An invoice is not a payment, a payment is not a bank transaction, and a transfer is not a
conversion. Each is its own record, linked to the others.

| Example step                       | Record                                                                    |
| ---------------------------------- | ------------------------------------------------------------------------- |
| Client owes $950                   | Invoice (USD)                                                             |
| Client pays $950                   | Payment (USD), allocated to the invoice                                   |
| $950 lands in the Wise USD account | Payment settlement + deposit transaction on that account                  |
| $400 converted to PKR              | Currency conversion: source amount, destination amount, actual rate, date |
| PKR lands in the bank account      | Transaction on the PKR account (made by the conversion or a transfer)     |
| Conversion fee                     | Its own fee transaction, linked to the conversion                         |

## Three currencies

1. **Invoice currency**: what the client owes. Fixed on the invoice.
2. **Settlement currency**: what actually arrived, on the payment.
3. **Reporting currency**: what summaries convert to, always with the rate and its date shown.

Totals in different currencies are never added together. Reports either show each currency
separately or convert to the reporting currency with the exchange-rate basis disclosed.

## International finance (Phase 5)

Implemented in `internal/money/fx.go` (maths), `internal/fx` (rates) and `internal/finance`
(accounts, transactions, transfers, conversions, settlements).

### Exchange rates

- A rate says **1 base = rate quote** (`USD→PKR 278.50`). Rates are decimals with up to 12
  decimal places, never floats, and are stored as **dated snapshots with their source**
  (`exchange_rates`: base, quote, rate, date, source). Snapshots are never edited or deleted.
  A provider keeps one snapshot per pair and day (fetching the same day again keeps the first);
  every manual entry is kept as its own snapshot, and the newest manual entry for a day is used.
  Records that used a rate (settlements, conversions) store their own copy of it.
- Sources: a configurable provider (`FX_PROVIDER`, default `currency-api`, which covers PKR) and
  **manual entry**, which is always available. For the same pair and day, a manual rate wins.
- To convert A→B on a date, the newest usable snapshot on or before that date is used, in this order
  of preference: newest date first; then a direct rate (A→B), its inverse (1 ÷ B→A), or a cross
  rate through USD ((USD→B) ÷ (USD→A)); then manual before provider. A derived rate's date is the
  older of the dates it was derived from.
- A snapshot older than **7 days** before the date it is needed for is not usable. If the newest
  usable rate is older than the staleness limit (`FX_STALE_AFTER_HOURS`, default 24 hours), the
  provider is asked once for fresh rates (at most once every 15 minutes per date) before falling back
  to what is stored.
- **No rate, no conversion.** When no usable rate exists, the request fails with a message asking
  for a rate to be entered. A missing rate is never treated as 1.0. Same-currency conversion is
  the identity (rate 1) and needs no snapshot.
- Every converted figure is returned with the rate, its date and its source.

### Conversion and rounding

```
converted   = round(amount × rate)                  to the target currency's minor units
inverse     = 1 ÷ rate                              16 significant decimal places, not rounded to minor units
implied     = destination ÷ source                  the actual rate of a conversion or settlement
```

Rates are never rounded to minor units; only amounts are. JPY results have no decimals, KWD results
have three.

### Accounts and balances

- An account (bank, wallet such as Wise or Payoneer, cash, card) has one currency, an opening
  balance and an opening date.
- Transactions carry a **signed** amount in the account's currency: money in is positive, money
  out is negative. Deposits are positive; withdrawals and fees are negative; adjustments may be
  either. No transaction may be dated before the account's opening date.
- `balance = opening balance + Σ amounts of transactions that are not voided`. It is never stored,
  so it cannot drift. Balances may go negative (cards, overdrafts).
- Transactions are voided, never deleted. Transactions made by a transfer, conversion or
  settlement are voided by voiding that record, which voids all of its transactions together.

### Transfers and conversions

- A **transfer** moves money between two of your accounts: an amount out of the source (in its
  currency) and an amount in to the destination (in its currency). If both accounts share a
  currency the amount in defaults to the amount out. It makes two transactions.
- A **currency conversion** exchanges money between two accounts in different currencies: source
  amount, and either the destination amount or the actual rate
  (`destination = round(source × rate)`). The actual rate stored is `destination ÷ source`.
- A **fee** on a transfer or conversion is its own negative fee transaction on the source account,
  in the source account's currency, linked to the transfer or conversion.
- Transfers and conversions between your own accounts are **not** money in or money out.

### Recording where a payment landed (settlement)

A payment (invoice currency) can land in an account in another currency. A settlement records it:

```
gross            = amount credited + fee                in the account (settlement) currency
actual rate      = gross ÷ payment amount settled
expected         = round(payment amount × market rate)  market rate on the payment's received date
FX difference    = gross − expected                     positive is a gain, negative a loss
```

- The settlement makes a **deposit** transaction of `gross` and, if there is a fee, a separate
  negative **fee** transaction of `fee`, linked to the deposit. The account's balance goes up by
  the amount credited.
- The FX difference is its own record (`fx_differences`), in the settlement currency. Fees are not
  part of it.
- The market rate is the rate on the payment's received date (rules above). It can be entered with
  the settlement (it is then also stored as a manual snapshot). If there is none, the settlement is
  refused with a request to enter one.
- If the payment and the account share a currency, the actual rate is 1 and there is no FX
  difference; the amount credited plus the fee must equal the amount settled.
- A payment can be settled in parts, but never for more than its amount. Voided payments can't be
  settled. Voiding a settlement voids its transactions and its FX difference.

### Reporting currency and conversion basis

- The reporting currency is one app setting. It defaults to the default business profile's
  currency (USD if there is none) and can be changed in Settings → Finance.
- **Totals are shown per currency by default.** Different currencies are added together only when a
  conversion basis is explicitly chosen:
  - `latest`: every amount at the rate on the report date (today, or the end of the period if it
    is in the past). The app sends the owner's local date as the report date, since their day
    may differ from the server's (UTC); it may be at most one day after today in UTC;
  - `transaction_date`: every amount at the rate on its own date (invoice issue date, payment
    received date, transaction date). Account balances are a position, not a flow, so they always
    use the report date. This basis uses stored rates only (it never calls the provider for each
    date); refresh or enter rates for the dates that are missing.
- Converted totals list every rate used with its date and source. Amounts whose rate is missing are
  left out, and the total is marked incomplete with the currencies that are missing.
- Dashboard figures: invoiced (issued invoices by issue date), payments received (by received
  date), expenses and operating surplus (income − expenses), outstanding and overdue (balances of issued invoices), money in and out of
  accounts (deposits, withdrawals, fees, adjustments; transfers and conversions between your own
  accounts are excluded), fees by what they were charged on, FX gains and losses, revenue by
  client and by project (invoiced) and monthly income (payments received, last 12 months).

### "Payments received" and "Applied to invoices"

Two different figures, named differently everywhere:

- **Payments received** (dashboard, reports "income"): every payment not voided, by received date,
  including any part left as client credit.
- **Applied to invoices** (invoice summary `collectedThisMonth`, payment detail): only the part of
  those payments allocated to invoices. Client credit applied later is counted when applied.

### Voiding a payment

Voiding a payment also voids, in the same database transaction, each of its settlements: the
deposit and fee transactions and the FX difference. Each settlement gets an audit entry
(`payment.settlement_voided`, cause `payment.voided`); the payment's audit entry records how many.
Statement rows matched to those deposits are restored (see reconciliation).

### Exchange-rate refresh

A background job fetches the latest rates once a day (and once at start) when a provider is
configured. With `FX_PROVIDER=none` nothing is scheduled. Stored rates are never changed; each
refresh adds that day's snapshot.

## Reports

- Period: this month, last month, this quarter, this year or custom dates. Per currency by default;
  converted only with an explicit basis, listing every rate used (as on the dashboard).
- **Income** is payments received (cash basis), by received date. **Expenses** are expense records,
  by expense date, in their own currency. **Operating surplus** = income − expenses. Fees and FX
  differences are reported separately and are not part of it.
- By month, by client (expenses without a client are "No client"), by project. An invoice belongs to
  a project when the work, expenses or estimate billed on it belong to that project; invoices
  billing several projects are one "Several projects" group and are never split. Income by project
  follows payment allocations; the part of a payment not applied to an invoice is "Not applied".
- FX gains and losses list each settlement with market and actual rate. Fees are grouped by what
  they were charged on (client payments, transfers, conversions, other).
- Outstanding by age: unpaid balances of invoices issued on or before the report date, by days past
  due on that date (not due, 1–30, 31–60, 61–90, 90+). No due date counts as not due. Balances are
  positions, so with a basis they are converted at the report date.
- Each report downloads as CSV: one row per group and currency, a converted total row when a basis
  is chosen, then the rates used.

## Bank statements and reconciliation

- **Import** is CSV only (no PDF, OCR or AI), at most 5 MB and 20,000 rows, UTF-8. The owner maps
  columns (date, description, a signed amount or money out/money in, optional balance and
  reference), picks the date format and decimal separator (suggested from the file), and sees every
  row checked before anything is saved. There are no bank-specific presets; the mapping can be
  remembered per account.
- Each imported row becomes a transaction with `source = import`, the original row kept verbatim
  (headers and values) and the statement's balance and reference. An import runs in one database
  transaction with the account locked, so the same file uploaded twice at once imports once.
- **Duplicates**: a row repeats a transaction already on the account when the date and amount are
  equal and the normalised description (case, spaces and punctuation ignored) or the reference is
  equal. Each existing transaction can only account for one row, so two identical rows in one file
  are both imported the first time and both skipped the second time.
- **Reconciliation** suggests, for each imported row, records already in the books: same amount
  (or the amount after its fees, or within an entered tolerance), within 5 days, and a reference
  match scores higher. Nothing is matched until the owner confirms it.
- Confirming a match with a transaction (payment deposit, transfer, conversion, fee, entered
  transaction) voids the imported copy and points it at that transaction, so the money counts once;
  the transaction (and its fees, when matched together) is marked reconciled. Matching an expense
  links the expense to the imported row and marks the row reconciled. A row with nothing in the
  books (interest, bank charges) can be kept as its own reconciled transaction, or turned into an
  expense.
- Voiding a matched record restores the imported row (audited), since the bank did move the money.
  Undoing a reconciliation does the same. Every match, confirmation and undo is in the audit log.
- Statement balance vs book balance on a chosen date: the statement balance is entered, or taken
  from the last imported row with a balance; the book balance is the opening balance plus every
  transaction not voided up to that date.
- **Expense ↔ transaction links**: an expense can be linked to the money out of an account that paid
  it (one transaction per expense). The expense keeps its own amount and currency. Voiding the
  transaction unlinks the expense.
- CSV downloads (reports, account transactions) neutralise cells that a spreadsheet would read as a
  formula (starting with `=`, `+`, `-`, `@`, tab or carriage return, except plain numbers).

## Decisions (confirmed 2026-12-26)

1. Taxes are per invoice, and optional.
2. Tax before or after discount is chosen per invoice (after is the default).
3. Overpayments become client credit, applicable to later invoices in the same currency.
