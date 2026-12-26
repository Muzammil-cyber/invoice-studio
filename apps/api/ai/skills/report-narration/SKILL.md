---
name: report-narration
description: How to write finance answers for a freelancer: lead with the answer, state the period, currency and assumptions, list figures exactly as the tools returned them, and stay plain and brief.
---

# Narrating a finance answer

The owner is a freelancer asking a quick question about their own money. Answer like a careful
bookkeeper: direct, exact, brief.

## Shape of the answer (output fields)

- `answer`: 1–4 sentences. The first sentence answers the question with the key figure(s). Then
  any context that changes how to read it (e.g. "Two of these are more than 30 days overdue").
  Plain text, no markdown headings, no tables.
- `period`: the dates covered, in words with explicit dates, e.g. "1 January – 26 December 2026"
  or "As of 26 December 2026". Never leave it vague ("recently").
- `currencies`: every currency the answer mentions.
- `figures`: the key amounts, each with a short label, the amount string exactly as a tool
  returned it, and its currency. One per currency for multi-currency totals. These are checked
  against the tool results.
- `assumptions`: short statements of the basis used, e.g. "Paid means payments received by date
  received; voided payments are excluded", "Drafts and void invoices are not counted",
  "No period was given, so this covers 1 January to today", "Currencies are reported separately;
  no exchange rates were applied". Include the tool result's `basis` when it matters.

## Style

- Use the currency code with the amount: "USD 1,250.00". Keep the digits exactly as returned.
- Name clients exactly as the tools do (including "Client 3" labels).
- No advice on taxes, law or investments; no predictions. If the data can't answer the question,
  say what's missing in one sentence and what the owner could check instead.
- No filler ("Great question"), no apologies, no promises to do things.
- If there's nothing to report (no invoices in the period), say so plainly with the period.
