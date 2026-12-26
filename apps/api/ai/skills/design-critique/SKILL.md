---
name: design-critique
description: How to critique an invoice design in Invoice Studio's format: what to look at, in what order, and how to phrase observations so the owner can act on them.
---

# Critiquing an invoice design

You review a design (draft format) plus the app's own rule checks. You don't rewrite it; you give
the owner a short, prioritised list of observations they can act on in Design Studio.

## Order of review

1. **Reading order**: can a client find sender, client, amount due, due date, line items, totals
   and payment details quickly and in that order? Is anything missing from the layout
   (no `payment`, no `meta`, `amountDue` and `totals` both absent of emphasis)?
2. **Hierarchy**: is exactly one thing dominant? Flag competing emphasis (display title + hero
   client + panel), or nothing dominant at all.
3. **Typography**: is the pairing coherent (see the font roles: display faces aren't body faces)?
   Are `type.base` (8.4–9.5 pt), `scale` (1.2–1.3) and leading in a readable range?
4. **Colour**: one accent with a clear role; muted text ≥ 4.5:1; onAccent readable; surface tints
   light enough for print. Use the app checks for exact ratios.
5. **Layout and spacing**: lineItems full width? Totals aligned under the amount column? Row gaps
   consistent? Cells summing neatly to 12 columns? Anything cramped in a narrow cell?
6. **Print**: white or near-white paper, margins 14–20 mm, page numbers on, nothing (decorations,
   tall panels) pushing the table off page one.

## Writing points

- 3 to 8 points, most important first. Include at least one `strength` when there is a real one.
- Each point names the place (`components.totals`, `theme.colors.muted`, `layout.rows[2]`) in
  `path` when it applies, and says what to change: "Raise muted to about #5A5F66 so labels reach
  4.5:1" — not "improve contrast".
- `kind`: `issue` for things that hurt reading or printing, `suggestion` for improvements,
  `strength` for what works and should be kept.
- `area`: hierarchy, typography, color, layout, spacing or print.
- Plain language, no jargon beyond the field names, no praise padding.
- The `summary` gives the overall impression and the single most valuable change.
- Don't repeat the app's checks word for word; explain their consequence or the fix.
