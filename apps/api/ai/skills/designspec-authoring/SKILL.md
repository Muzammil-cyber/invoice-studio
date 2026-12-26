---
name: designspec-authoring
description: How to write a valid Invoice Studio design in the AI output format: every field, the component registry, bundled fonts, layout grid rules and the checks the app runs. Always loaded for design work.
---

# Writing an Invoice Studio design

An invoice design is **data, not code**: page settings, a theme (fonts, colours, type scale), a
grid layout of rows and cells, the components placed in those cells, and optional background
decorations. The app fills every component with real invoice data when it renders. You never
write invoice content (names, numbers, dates, amounts) into a design.

You write the design in the **draft format** defined by the output schema. The app converts it
to its internal `DesignSpec` (version 1), then checks it with the same rules it uses for designs
people save. If anything fails you get the problems back once to fix.

## The draft format, field by field

Every field is always present. Where the app has "not set", the draft uses a sentinel value.

| Field | Meaning | Allowed values |
| --- | --- | --- |
| `rationale` | One or two plain sentences for the owner about the direction | text |
| `name` | Design name shown in template lists | 1–80 characters |
| `description` | One sentence describing the look | up to 300 characters |
| `page.size` | Paper size | `a4` (210×297 mm) or `letter` (216×279 mm) |
| `page.margins.top/right/bottom/left` | Page margins in millimetres | 5–60 each; 14–20 is typical |
| `page.pageNumbers` | "Page n of total" on multi-page invoices | true/false; true is recommended |
| `theme.fonts.heading/body/mono` | Font families | only the bundled fonts listed below |
| `theme.fonts.numbers` | Font for amounts and figures | `body` or `mono` |
| `theme.colors.*` | Seven colour tokens | `#RRGGBB` only |
| `theme.type.base` | Body size in points | 7–14; 8.4–9.5 suits invoices |
| `theme.type.scale` | Ratio between heading sizes | 1.05–1.6; 1.2–1.3 is typical |
| `theme.type.headingWeight` | Heading weight | `regular` or `bold` |
| `theme.type.display` | Size of a `display` title, points | 20–120, or **0 = automatic** |
| `theme.type.leading` | Line spacing in em | 0.3–1.2, or **0 = default** (0.58–0.65 reads well) |
| `theme.ruleWeight` | Base rule thickness in points | 0.25–3; 0.5–0.8 is typical |
| `dark.enabled` | Whether there is a dark colour variant | true/false |
| `dark.colors.*` | Dark variant tokens (ignored when `enabled` is false) | `#RRGGBB` |
| `layout.columns` | Grid columns | 1–12; use 12 |
| `layout.gutter` | Space between columns, mm | 0–20; 5–8 is typical |
| `layout.rows[].gap` | Space above a row, mm | 0–60, or **-1 = default** |
| `layout.rows[].cells[].components` | Component ids stacked top to bottom | ids from `components` |
| `layout.rows[].cells[].span` | Columns the cell covers | 1–12 |
| `layout.rows[].cells[].offset` | Empty columns before the cell | 0–11, usually 0 |
| `layout.rows[].cells[].gap` | Space between stacked components, mm | 0–40, or **-1 = default** |
| `layout.rows[].cells[].align` | Vertical alignment in the row | `top` or `bottom` |
| `components[].id` | Unique id, letters/digits/`_`/`-`, starting with a letter | e.g. `lineItems`, `ruleTop` |
| `components[].type` | Registry type | see the registry |
| `components[].variant` | One of the type's variants, or empty for its default | see the registry |
| `components[].visible` | Shown or hidden | true for anything you place |
| `components[].props[]` | `{key, value}` pairs; value is text | only props the type defines |
| `decorations[]` | Background shapes (see below) | usually `[]` |

Prop values are text: numbers as `"14"`, booleans as `"true"`/`"false"`, enums as the value
(`"accent"`). Leave a prop out to use its default — don't list every prop.

## Colour tokens

| Token | Used for | Rule |
| --- | --- | --- |
| `background` | Paper | Keep `#FFFFFF` or a very light tint for print |
| `text` | Body text and figures | ≥ 4.5:1 on `background` and on `surface` |
| `muted` | Labels, secondary details | ≥ 4.5:1 on `background` (3:1 is the hard minimum) |
| `accent` | The one emphasis colour: amount due, bands, rules | — |
| `onAccent` | Text drawn on `accent` (bands, panels) | ≥ 4.5:1 on `accent` |
| `rule` | Hairlines and table rules | decorative; no contrast rule |
| `surface` | Tinted boxes, table stripes, header fills | `text` must stay ≥ 4.5:1 on it |

Contrast below 3:1 is an **error** (the design is rejected); 3–4.5:1 is a warning.
Divider `color` props and decoration `fill`/`stroke` may name a token instead of a hex value.

## Component registry

| Type | What it shows | Variants (empty = the default look) | Props (kind, range, default) |
| --- | --- | --- | --- |
| `title` | Document title ("Invoice") and number | `plain`, `display` (huge, sized by `theme.type.display`) | `align` enum left/right (left) |
| `brand` | Logo and business name (or the name alone as a wordmark) | none | `useLogo` bool (true), `logoHeight` number 4–40 mm (14), `showName` bool (true) |
| `masthead` | Brand and title in one row | `split`, `band` (full-bleed accent band; **must be in the first row**) | `useLogo`, `logoHeight`, `showName`, `logoTile` bool (true) |
| `business` | Who the invoice is from | none | `showLabel` bool (true) |
| `client` | Who it is billed to | `plain`, `hero` (client name as a large headline) | `showLabel` bool (true), `size` number 18–72 pt (40, hero), `color` token (text, hero) |
| `meta` | Dates, terms, references | `stack`, `inline`, `cells`, `columns`, `ledger` | `columns` number 1–6 (4; cells/columns) |
| `amountDue` | Amount due, emphasised | `display`, `compact`, `panel` (solid accent block) | `showMeta` bool (false, panel), `minHeight` number 0–200 mm (0, panel), `bleed` bool (true, panel) |
| `lineItems` | Table of work (**required**, flows across pages, wide) | `minimal`, `ruled`, `striped`, `ledger` | `showQuantity` bool (true), `numbered` bool (false) |
| `totals` | Subtotal, discount, taxes, total (**required**) | `stack`, `boxed`, `band`, `ledger` | `width` number 30–100 % of its cell (55) |
| `payment` | How to pay (bank details) | `table`, `stack` | none |
| `notes` | Notes to the client (flows) | none | none |
| `divider` | Horizontal rule | none | `weight` number 0.5–8 × ruleWeight (1), `color` token (rule), `double` bool (false) |
| `spacer` | Vertical space | none | `height` number 1–60 mm (6) |

Types with no variants must have `variant: ""`.

## Bundled fonts (the only ones available)

Bricolage Grotesque, Crimson Pro, Geist Mono, IBM Plex Serif, Instrument Sans, Instrument Serif,
JetBrains Mono, Libre Baskerville, Lora, Outfit, Work Sans, Young Serif.

`mono` should be Geist Mono or JetBrains Mono. See the typography-pairing skill for pairings.

## Layout rules the app enforces

1. Every component id in a cell must exist in `components`, and every component is placed
   **exactly once**. An unplaced component is a warning; placing one twice is an error.
2. In each row, the sum of `offset + span` over its cells must be **≤ `layout.columns`**.
3. `lineItems` and `totals` must both exist, be visible and be placed.
4. `lineItems` is wide: give its cell at least half the grid (12 columns is best). Narrower is a warning.
5. A `masthead` with variant `band` must be in row 0.
6. Variants and props must match the registry exactly; unknown props are errors.
7. Up to 30 rows, 12 cells per row, 12 components per cell, 40 decorations.

Flowing content (`lineItems`, `notes`) is never absolutely positioned; it breaks across pages
on its own. Put `lineItems` in its own full-width row, then totals beside payment details or
notes in the row after it.

## Decorations

Background shapes drawn behind content: `type` `rect`, `circle` or `line`; `x`, `y` (mm from
the page's top-left corner; -50 to 300 / 350), `w`, `h` (0–400 mm), `fill` and `stroke` (token or
hex, or empty), `thickness` (0–20), `angle` (-360–360), `opacity` (0–1), `pages` (`all` or
`first`). Keep them away from the content area or at low opacity (≤ 0.12) so text stays readable.
Most good invoice designs need none: use `[]` unless the brief asks for graphic shapes.

## Building a design, step by step

1. Pick a direction from design-styles-catalog that fits the brief.
2. Choose fonts (typography-pairing) and colours (color-and-contrast); check contrast.
3. Lay out rows: header (title/brand or masthead), parties (business, client, meta), optional
   amountDue, the full-width lineItems row, then totals with payment or notes, then notes.
4. List every component you placed in `components` with its variant and only the props you change.
5. Re-check: each id placed once, row spans ≤ columns, required components present, contrast.

The reference file `example-spec.json` is the built-in "Spec" template in this exact format.
