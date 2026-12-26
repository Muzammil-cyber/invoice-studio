---
name: color-and-contrast
description: Building an invoice palette from Invoice Studio's seven colour tokens, meeting WCAG contrast ratios the app checks, and writing dark variants.
---

# Colour and contrast

## The seven tokens

`background`, `text`, `muted`, `accent`, `onAccent`, `rule`, `surface` (see designspec-authoring
for what each is used for). Every value is `#RRGGBB`.

## Contrast the app checks (WCAG 2 ratios)

| Pair | Error below | Warning below |
| --- | --- | --- |
| text on background | 3:1 | 4.5:1 |
| muted on background | 3:1 | 4.5:1 |
| text on surface | 3:1 | 4.5:1 |
| onAccent on accent | 3:1 | 4.5:1 |

Aim for ≥ 4.5:1 on all four. Relative luminance: convert each channel c/255 to linear
(c ≤ 0.04045 ? c/12.92 : ((c+0.055)/1.055)^2.4), L = 0.2126 R + 0.7152 G + 0.0722 B, ratio =
(L1 + 0.05)/(L2 + 0.05). Useful anchors on white (#FFFFFF):

| Colour | Ratio on white | Use |
| --- | --- | --- |
| #000000 | 21:1 | text |
| #1F2328 / #24292F | ~15:1 | text |
| #5A5F66 | ~6.4:1 | muted |
| #6B7078 | ~5.0:1 | muted (near the floor) |
| #767676 | 4.5:1 | lowest safe muted grey |
| #8A8F96 | ~3.3:1 | too light for muted (warning) |
| #2335C8 (ultramarine) | ~8.7:1 | accent; white onAccent works |
| #00796B (teal) | ~5.3:1 | accent; white onAccent works |
| #9E2A5E (raspberry) | ~7:1 | accent; white onAccent works |
| #1E5A43 (ledger green) | ~8:1 | accent; white onAccent works |
| #4B2BD9 (violet) | ~8:1 | accent; white onAccent works |
| #1B2A4A (navy) | ~14:1 | accent; white onAccent works |
| #E8A33D (amber) | ~2.1:1 | accent only with dark onAccent (#1A1A1A) |

Light, saturated accents (yellow, amber, light green, sky blue) need a **dark** `onAccent`.

## Building a palette

1. Start from white paper (`#FFFFFF`) or a barely tinted paper (e.g. `#FBFAF7`). Invoices print.
2. Pick `text`: near-black, optionally tinted toward the accent hue (green-black `#17261F`,
   aubergine `#221D33`, ink `#1A1433`). Pure black suits Swiss styles.
3. Pick one `accent` with a clear role. Navy, ink blue, teal, deep green, raspberry, violet and
   brick red read as professional. Avoid neon and pure primaries (#FF0000, #00FF00).
4. `muted`: a grey or tinted grey at 5–7:1 on the background.
5. `rule`: a light tint of the text or accent hue (contrast ~1.3–1.8:1 on the background).
6. `surface`: a very light tint of the accent (e.g. `#EEF2F4`, `#F1EFF8`, `#EBF3EE`); check
   `text` on it.
7. `onAccent`: white for dark accents, near-black for light accents.

## Dark variants (optional, screen only)

Set `dark.enabled` true only when the brief asks for it or the style is a dark-first look.
Dark tokens: background `#12161B`–`#1E1E24`, text `#E6EAEE`-ish, muted ~`#9AA4AE` (≥ 4.5:1 on the
dark background), accent lightened so it stays visible on dark (e.g. teal `#00796B` →
`#26A69A`), onAccent dark when the accent is light, rule and surface a step lighter than the
background. PDFs always print the light colours.

## Mistakes

- Light grey muted text on white (fails 4.5:1).
- White text on a light accent band.
- Two competing saturated colours: there is one accent token for a reason.
- A tinted background dark enough to make printed pages muddy.
