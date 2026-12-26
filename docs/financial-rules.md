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

| Example step                       | Record                                                                           |
| ---------------------------------- | -------------------------------------------------------------------------------- |
| Client owes $950                   | Invoice (USD)                                                                    |
| Client pays $950                   | Payment (USD), allocated to the invoice                                          |
| $950 lands in the Wise USD account | Transaction on that account (V1.5)                                               |
| $400 converted to PKR              | Currency conversion: source amount, destination amount, actual rate, date (V1.5) |
| PKR lands in the bank account      | Transaction on the PKR account (V1.5)                                            |
| Conversion fee                     | Its own fee record (V1.5)                                                        |

## Three currencies

1. **Invoice currency**: what the client owes. Fixed on the invoice.
2. **Settlement currency**: what actually arrived, on the payment.
3. **Reporting currency**: what summaries convert to, always with the rate and its date shown.

Totals in different currencies are never added together. Reports either show each currency
separately or convert to the reporting currency with the exchange-rate basis disclosed.

## Decisions (confirmed 2026-12-26)

1. Taxes are per invoice, and optional.
2. Tax before or after discount is chosen per invoice (after is the default).
3. Overpayments become client credit, applicable to later invoices in the same currency.
