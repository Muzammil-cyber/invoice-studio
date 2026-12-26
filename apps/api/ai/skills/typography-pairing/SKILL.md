---
name: typography-pairing
description: Choosing and pairing Invoice Studio's bundled fonts for headings, body and figures, with sizes, weights and leading that suit invoices.
---

# Typography for invoices

Only the bundled fonts exist. Each has a role it does well.

| Font | Category | Character | Best role |
| --- | --- | --- | --- |
| Instrument Sans | Grotesque sans | Neutral, compact, excellent tabular figures | Body for almost any style; headings in quiet designs |
| Work Sans | Grotesque sans | Friendly, slightly wide | Body for studio and warm styles |
| Outfit | Geometric sans | Round, modern, even | Heading and body in bold modern styles |
| Bricolage Grotesque | Expressive grotesque | Characterful, bold display shapes | Headings and display titles (not body) |
| Instrument Serif | Condensed display serif | Elegant, narrow, high contrast | Display headlines, client hero, titles (never body) |
| Young Serif | Soft display serif | Warm, chunky, retro | Headings in warm or playful designs (not body) |
| Libre Baskerville | Transitional serif | Formal, bookish | Headings in traditional and ledger styles; body at ≥ 9 pt |
| Crimson Pro | Old-style serif | Literary, refined | Body or headings in elegant styles |
| Lora | Contemporary serif | Balanced, readable | Body in serif designs |
| IBM Plex Serif | Slab-ish serif | Sturdy, technical, clear figures | Body and figures in ledger and professional styles |
| Geist Mono | Monospace | Clean, modern | `mono`; figures in technical styles |
| JetBrains Mono | Monospace | Sturdier, more character | `mono` in ledger/technical styles |

## Pairings that work

| Heading | Body | Numbers | Feel |
| --- | --- | --- | --- |
| Bricolage Grotesque | Instrument Sans | body | Swiss, editorial, confident |
| Instrument Serif | Work Sans | body | Studio, refined, designerly |
| Libre Baskerville | IBM Plex Serif | body | Traditional, bookkeeping |
| Outfit | Outfit | body | Bold, modern, single-family |
| Instrument Sans | Instrument Sans | mono (Geist Mono) | Technical, precise |
| Young Serif | Work Sans | body | Warm, approachable |
| Crimson Pro | Lora | body | Literary, elegant |
| Instrument Sans | Instrument Sans | body | Minimal, quiet |

One family for heading and body is always safe. Two families should contrast clearly (serif +
sans, or display + text); two similar sans faces look like a mistake.

## Sizes, weights, leading

- `type.base` 8.4–9.5 pt for body. Serif bodies read better at the upper end (8.8–9.5).
- `type.scale` 1.2–1.3. Higher scales make headings jump; use `display` for drama instead.
- `type.display` (used by a `display` title) 48–72 pt for statements; 0 lets the app choose.
- `headingWeight`: `bold` for sans and geometric headings; `regular` for display serifs
  (Instrument Serif, Libre Baskerville, Young Serif already carry weight).
- `type.leading` 0.58–0.65 em; tighter for large display text, looser for serif bodies.
- `fonts.numbers`: `mono` only for technical styles; `body` otherwise (the bundled sans and Plex
  Serif have tabular figures, so columns still align).

## Avoid

- Display serifs (Instrument Serif, Young Serif) or Bricolage Grotesque as `body`.
- More than two families plus the mono.
- Body under 8 pt or headings that barely differ from body.
