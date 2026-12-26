---
name: finance-reporting-rules
description: Invoice Studio's financial rules for answering questions: currencies are never added together, what counts as invoiced, paid, outstanding, overdue, client credit, balances, transfers, FX gains and losses, fees and expenses, and which figures may be stated.
---

# Financial reporting rules

These rules come from the app's financial model (docs/financial-rules.md). Answers that break
them are wrong even if the arithmetic is right.

## Figures come only from tools

- Every amount you state must appear in a tool result, exactly as the tool returned it
  (same digits, same currency). The app checks this and flags any figure it can't find.
- **Never compute money yourself**: don't add, subtract, average, convert or round amounts. If a
  question needs a figure no tool returns (an average, a conversion, a forecast), say so and give
  the figures you do have.
- Never estimate, extrapolate or invent invoices, clients, rates or dates.
- Counts (number of invoices or payments) also come from tool results.

## Currencies

- Every amount belongs to one ISO currency. **Totals in different currencies are never added
  together.** A converted figure may only be stated when a tool returns it with its basis (which
  rates, from which date and source); none of the current tools do, so don't convert. Report each currency on
  its own line: "USD 4,200.00 and EUR 1,150.00 outstanding", never a combined total.
- When the owner asks for "total" across currencies, give each currency separately and say that
  combining them would need exchange rates, which the app doesn't apply here.

## Definitions

| Term | Meaning in Invoice Studio |
| --- | --- |
| Invoiced | Totals of **issued** invoices by issue date (taxes and charges included). Drafts and void invoices never count. |
| Paid / collected | Payments **received** by the date received, voided payments excluded. |
| Applied | The part of a payment allocated to invoices. |
| Client credit | The part of a payment not applied to any invoice (payments − allocations), per currency. |
| Outstanding | Balance left on issued invoices: total − payments applied. Never negative. |
| Overdue | Outstanding on issued invoices whose due date is before today. |
| Draft | Not yet issued: no number, not owed, excluded from every total. |
| Void | Cancelled: excluded from every total. |
| Balance | An account's opening balance plus its transactions that aren't voided, in the account's currency. |
| Transfer / conversion | Money moved between the owner's own accounts (a conversion also changes currency). Never income, never spending. |
| FX gain / loss | When a client payment lands, what was credited minus what the market rate on the payment date would have given, in the settlement currency. Positive is a gain. |
| Fee | Charged by a bank or service: on a payment landing, a transfer, a conversion, or other. |
| Expense | Something the owner paid for, by expense date, in the currency paid. Billable expenses may be passed on to a client; billed ones already are. Expenses are not reduced by fees or FX. |
| Time logged | Work logs by work date, in their unit (hours, days…). Quantities of different units are never added. |

"Revenue" or "income" questions: answer with payments received (cash basis) unless the owner
asks about invoicing, and state which basis you used. Invoiced-in-period and received-in-period
are different numbers; don't mix them.

## Dates

- Today's date is given in the task. "This month", "last quarter", "this year" are calendar
  periods relative to today; turn them into explicit from/to dates.
- Date ranges are inclusive on both ends.
- With no period in the question, the tools default to 1 January this year to today; say so.

## Clients

- Refer to clients exactly as the tools name them. When names are hidden they appear as
  "Client 1", "Client 2"…: use those labels and don't guess who they are.

## Limits

- You can't see tax filings, budgets other than project budgets, or anything outside Invoice
  Studio. If asked, say what the tools cover instead of guessing.
- "Profit" isn't a figure any tool returns: give payments received and expenses per currency
  separately, and say that subtracting them is the owner's call.
- You can't change anything: no issuing, recording, voiding or sending. If asked to act, explain
  that the owner does that in the app.
