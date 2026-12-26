---
name: invoice-design-principles
description: What makes an invoice design work: the reading order a client follows, hierarchy, what must stand out, print and multi-page behaviour, and common mistakes to avoid.
---

# Invoice design principles

An invoice is a working document. The person who opens it — often someone in accounts who has
never met the freelancer — needs to answer four questions in this order:

1. **Who is this from, and is it for us?** (brand, business, client)
2. **How much, and by when?** (amount due, due date)
3. **What is it for?** (line items, totals)
4. **How do I pay?** (payment details, reference/number)

Design for that order. Beauty that slows these answers down is a defect.

## Hierarchy

- Give exactly **one** element the strongest emphasis. Usually it is the amount due
  (`amountDue` display or panel) or, in studio styles, the client's name (`client` hero). Not both
  at full strength: if the client is the hero, keep `amountDue` out or `compact`.
- The title can be large (`title` display) only if nothing else competes at that size.
- Labels (`muted`) are quieter than values (`text`). Don't make labels accent-coloured.
- Use the accent colour for one or two things, not five. Spreading it everywhere removes its meaning.

## Structure that always works

- Header row: brand on one side, title/number on the other (or a `masthead`).
- Parties row: business and client side by side (4 + 4 columns) with `meta` beside them or below.
- A full-width `lineItems` row (span 12). Tables need width: descriptions wrap badly in narrow cells.
- Totals right-aligned under the amount column: a cell of 5–6 columns with `offset` pushing it
  right, `totals.width` 100. Payment details or notes go in the left cell of the same row.
- Notes last.

## Print and multi-page

- Invoices are printed and saved as PDF. Keep `background` white or nearly white; dark designs
  belong in `dark` variants, which are for screen only.
- Margins: 14–20 mm. Less than 12 mm risks printer clipping; more than 25 mm wastes the page.
- Long invoices span pages: only `lineItems` and `notes` flow. Keep everything else compact so the
  first page shows the parties, the amount and the start of the table.
- Turn `page.pageNumbers` on.
- Very large display sizes (> 90 pt) and tall panels (`minHeight` > 120) push the table to page 2.

## Space

- Row gaps of 8–16 mm separate groups; 4–8 mm keeps related things together. Consistent gaps
  matter more than any exact value.
- A 12-column grid with 5–8 mm gutters gives clean alignments: use spans of 4, 6, 8 and 12.
- Whitespace is not empty: it groups. Don't fill space with decorations.

## Common mistakes

- Two or three things competing for attention (huge title + hero client + panel).
- Pale grey labels that fail contrast (muted must be ≥ 4.5:1 on background).
- Decorative shapes behind the table or totals.
- Payment details hidden at the bottom in tiny type, or missing from the layout.
- Novel layouts that break the reading order (totals above line items, client below the table).
- Using a display or script-like face for body text or figures.
