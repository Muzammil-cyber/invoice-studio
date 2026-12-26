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
taxable   = subtotal − discount
tax_i     = round(taxable × rate_i / 100)         for each tax, on the whole invoice
total     = taxable + Σ tax_i + Σ charges
balance   = total − Σ payment allocations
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
| Balance may be negative                           | That is an overpayment, shown as credit, never hidden                              |

Charges (courier, bank fees passed on) are **not taxed** in V1.

## Decisions recorded on each issued invoice

An issued invoice stores the rules it was calculated with, so it never changes when
defaults change later:

- rounding mode (`half_away_from_zero`),
- tax mode (`per_invoice` in V1; `per_line` may be added later),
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

## Open questions (to confirm before Phase 2)

1. Is per-invoice tax enough for V1, or do you need per-line tax rates (different taxes on different lines)?
2. Should discounts apply before tax (current rule) everywhere, or do some of your clients need tax on the pre-discount amount?
3. Should overpayments be carried as client credit applicable to the next invoice in V1, or only shown?
