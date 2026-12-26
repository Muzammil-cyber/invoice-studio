---
name: design-styles-catalog
description: A catalogue of invoice design directions (Swiss, minimal, studio, ledger, technical, bold block, warm, elegant, corporate), each as concrete layout, component, type and colour choices in Invoice Studio's format.
---

# Design styles catalogue

Pick the direction that best fits the brief, then adapt it. Each entry lists the choices that
create the look; the six built-in templates (Margin, Grid, Spec, Folio, Ledger, Block) are
proven starting points. When asked for several variations, use **different directions**, not
the same layout in different colours.

Briefs map to directions roughly like this: "clean", "simple", "minimal" → Minimal or Margin;
"modern", "bold", "startup" → Block or Swiss; "designer", "studio", "creative" → Studio;
"formal", "traditional", "law", "accounting" → Ledger or Elegant; "developer", "engineering",
"technical" → Technical; "corporate", "agency", "consulting" → Corporate; "friendly", "warm",
"handmade" → Warm.

## Swiss / editorial (built-in Grid)
- Layout: 12 columns, gutter 5. Row 0: `title` display span 8 + `brand` span 4 aligned bottom.
  Row 1: three 4-column cells, each a thick `divider` (weight 4, color text) above `business`,
  `client`, `meta` (inline). Row 2: `amountDue` display span 8. Then lineItems (ruled), totals.
- Type: Bricolage Grotesque headings (bold), Instrument Sans body, display 60–70, leading 0.58.
- Colour: black text, one strong accent (ultramarine #2335C8) used only for the amount due.

## Minimal / whitespace (built-in Margin)
- Layout: narrow left column (span 4) stacking business, client, meta (stack), payment (stack);
  wide right column (span 8) stacking lineItems (minimal), totals (stack, width 70), notes.
- Type: one family (Instrument Sans) at regular heading weight. No display sizes.
- Colour: accent equal to the text colour (#2B2F36) — monochrome; generous margins and gaps (18).

## Technical / precise (built-in Spec)
- Layout: `masthead` band in row 0; business/client 6 + 6; `meta` cells (columns 4) full width;
  lineItems striped; payment 6 + totals boxed 6.
- Type: Instrument Sans throughout, `numbers: mono` with Geist Mono.
- Colour: teal or slate accent (#00796B), cool greys, surface #EEF2F4. Dark variant suits it.

## Studio / designer (built-in Folio)
- Layout: brand (span 7) + title plain align right (span 5), both aligned bottom; `client` hero
  (size 40–50, color accent) full width; divider + meta columns; lineItems minimal; notes + totals;
  business and payment as a sign-off row at the bottom.
- Type: Instrument Serif headings (regular), Work Sans body.
- Colour: white paper, a deep jewel accent (raspberry #9E2A5E, plum, forest) used only on the client name.

## Ledger / bookkeeping (built-in Ledger)
- Layout: brand + business (span 7) beside meta ledger (span 4, offset 1); a `divider` double
  (color accent, weight 1.2); title + client; lineItems ledger with `numbered` true; payment + totals ledger.
- Type: Libre Baskerville headings (regular), IBM Plex Serif body and figures.
- Colour: green-black text (#17261F), bookkeeping green accent (#1E5A43), green-grey rules (#B7CCBF).

## Bold block (built-in Block)
- Layout: brand + title display (span 7) beside `amountDue` panel (span 5, showMeta true,
  minHeight 80–95) bleeding to the top-right corner; business/client 4 + 4; lineItems ruled;
  payment 6 + totals stack (span 5, offset 1).
- Type: Outfit for everything, bold headings, display ~52.
- Colour: one saturated accent (violet #4B2BD9, cobalt, emerald) with white onAccent. Dark variant suits it.

## Corporate / agency
- Layout: `masthead` split in row 0 (logo on a tile, title right); a thin divider; business,
  client, meta (stack) in three 4-column cells; lineItems striped or ruled; payment (table) +
  totals boxed (width 100).
- Type: Instrument Sans or Work Sans, bold headings, base 9.
- Colour: navy (#1B2A4A) or deep blue accent, neutral greys, light blue-grey surface.

## Warm / approachable
- Layout: brand + title plain; business/client 6 + 6; meta inline; lineItems minimal;
  notes + totals stack; plenty of row gap (12–16).
- Type: Young Serif headings (regular), Work Sans body.
- Colour: very lightly tinted paper (#FBFAF7), brown-black text (#2A2420), terracotta or brick
  accent (#A3462D) with white onAccent; surface a pale sand (#F4EEE6).

## Elegant / formal
- Layout: brand left and title plain right (align right) in row 0, generous top margin (20–24);
  client plain; meta columns; lineItems minimal; totals stack under the amount column; a thin
  accent divider (weight 0.5–1) above payment. Text can't be centred, so balance comes from
  symmetric spans and offsets.
- Type: Crimson Pro or Libre Baskerville headings (regular), Lora body, base 9.2–9.5.
- Colour: ink text (#1E1B24), muted plum-grey, a restrained accent (deep wine #6B1E3A or
  dark gold-brown #7A5A1E with white onAccent).

## Variation strategy

For three variations from one brief: (1) the closest direction done straightforwardly, (2) a
bolder direction with a different header structure (masthead band, block panel or display
title), (3) a quieter direction (Minimal or Margin-like). Change layout and type, not only colour.
