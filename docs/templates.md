# Built-in templates

Invoice Studio ships six built-in designs. Each one is a DesignSpec JSON file in
`apps/api/internal/design/templates/`, drawn by the Typst component library in
`apps/api/internal/render/typst/lib/`. They are built to look different from each other:
each has its own layout, not just its own colours.

| Id       | Name   | Layout                                                                                          | Memorable element                                           |
| -------- | ------ | ----------------------------------------------------------------------------------------------- | ----------------------------------------------------------- |
| `margin` | Margin | Narrow details column on the left, the work and total on the right                              | Whitespace                                                  |
| `grid`   | Grid   | Swiss 12-column grid with thick rules over three detail columns                                 | Huge heading, ultramarine amount due                        |
| `spec`   | Spec   | Full-width colour band, a row of detail cells, striped table                                    | Teal masthead, monospaced figures (has a dark variant)      |
| `folio`  | Folio  | Small masthead, then the client's name as a headline; the sender signs off at the bottom        | The client's name, large, in a serif                        |
| `ledger` | Ledger | Sender and a ruled schedule of dates side by side, a double rule, then a ruled accounting table | Column rules, numbered lines, a double rule under the total |
| `block`  | Block  | A tall block of colour in the top-right corner; everything else plain and left-aligned          | The amount-due panel (has a dark variant)                   |

This page holds the briefs for the three added in Phase 3 (Folio, Ledger, Block). Each was
checked against the list of generic defaults in the frontend-design skill before it was built.

---

## Folio — for designers and studios

**Who it suits:** designers, illustrators and small studios who think of an invoice as part of
the work they present. The client is the most important name on the page, so it gets the
biggest type.

**Palette**

| Role    | Hex       | Notes                                                            |
| ------- | --------- | ---------------------------------------------------------------- |
| Paper   | `#FFFFFF` | Plain white, so printed copies match the screen                  |
| Ink     | `#221D33` | Aubergine-black for text, not a neutral grey-black               |
| Muted   | `#665F74` | Labels and contact details (6.0:1 on white)                      |
| Accent  | `#9E2A5E` | Deep raspberry, used only for the client's name (7.1:1 on white) |
| Rule    | `#E3DCE6` | Light lilac-grey rules                                           |
| Surface | `#F7EFF3` | Blush tint (not used by default; available for edits)            |

**Type:** Instrument Serif (a condensed display serif) for the headline, the title and the
wordmark; Work Sans for everything else, with tabular figures in the table.

**Layout**

```
┌──────────────────────────────────────────────┐
│ [logo] Northwind Studio              Invoice │
│                                 INV-2027-001 │
│                                              │
│ Billed to                                    │
│ Northwind Labs GmbH          ← 46 pt serif,  │
│                                raspberry     │
│ Lena Fischer            accounts@…           │
│ Torstraße 101           VAT DE…              │
│ ──────────────────────────────────────────── │
│ Issued     Due        Currency    Terms      │
│ 5 Jan      19 Jan     USD         Net 14     │
│                                              │
│ Description                 Qty  Rate Amount │
│ ════════════════════════════════════════════ │
│ …                                            │
│ Notes …                     Subtotal   …     │
│                             Total due  …     │
│                                              │
│ From                 Payment details         │
│ Northwind Studio     Account name  …         │
└──────────────────────────────────────────────┘
```

Left-aligned throughout. Only the title is right-aligned, so it sits opposite the brand.
The sender's details move to the bottom, like a sign-off at the end of a letter.

**Memorable element:** the client's company (or name, when there is no company) set as the
page headline. Very long names shrink so they stay within about two lines.

**Review against the generic defaults.** The obvious direction for a "designer" invoice is
cream paper, a high-contrast serif and a warm clay accent, which is the most common generated
look. Folio keeps the serif headline but uses plain white paper and a raspberry accent instead.
An early plan put a large pale circle behind the headline; it was cut because it was
decoration for its own sake and competed with the name. Labels stay in sentence case, and the details are
set as plain columns rather than a dot-separated string.

New library pieces: the `hero` variant of `client` (props `size`, `color`), the `columns`
variant of `meta`, and the `align` prop of `title`.

---

## Ledger — for accountants' clients and careful bookkeepers

**Who it suits:** consultants and contractors whose clients' finance teams read every line,
and anyone who likes an invoice that looks as if it came from a set of books.

**Palette**

| Role    | Hex       | Notes                                                     |
| ------- | --------- | --------------------------------------------------------- |
| Paper   | `#FFFFFF` | White                                                     |
| Ink     | `#17261F` | Green-black                                               |
| Muted   | `#53625A` | Labels (6.4:1 on white)                                   |
| Accent  | `#1E5A43` | Bookkeeping green for the double rule and the header rule |
| Rule    | `#B7CCBF` | Green-grey ledger ruling                                  |
| Surface | `#EBF3EE` | Pale green tint behind the table header                   |

**Type:** Libre Baskerville for the title; IBM Plex Serif for the body and all figures
(tabular), so amounts read like a printed statement.

**Layout**

```
┌──────────────────────────────────────────────┐
│ [logo]                     ┌───────────────┐ │
│ Northwind Studio           │ Issued  5 Jan │ │
│ Design and development     │ Due    19 Jan │ │
│ 1 Sample Rd, Sampletown    │ Terms  Net 14 │ │
│                            └───────────────┘ │
│ ════════════════════════════════════════════ │ ← double rule, green
│ Invoice                    Billed to         │
│ INV-2027-002               Northwind Labs    │
│                                              │
│ ┌──┬──────────────────────┬────┬─────┬─────┐ │
│ │  │ Description          │Qty │Rate │Amnt │ │ ← tinted header
│ ├──┼──────────────────────┼────┼─────┼─────┤ │
│ │1 │ Code review…         │2hrs│47.50│95.00│ │
│ │2 │ …                    │    │     │     │ │
│ └──┴──────────────────────┴────┴─────┴─────┘ │
│ Payment details            Subtotal     …    │
│ Account name  …            Total due  $8,122 │
│                                       ══════ │ ← double rule
│ Notes …                                      │
└──────────────────────────────────────────────┘
```

**Memorable element:** accounting ruling: rules between the columns, numbered lines, and the
bookkeeper's double rule under the total figure.

**Review against the generic defaults.** Hairline rules and dense columns can slip into the
"broadsheet newspaper" look. Here every rule has a job taken from bookkeeping: column rules
separate figures, the double rule marks a final total, and the dates sit in a ruled schedule
rather than in newspaper-style columns. The rules are green-grey, not black hairlines, and the
body face is a sturdy text serif rather than a high-contrast display serif.

New library pieces: the `ledger` variants of `lineItems`, `totals` and `meta`, the `numbered`
prop of `lineItems`, and the `double` prop of `divider`.

---

## Block — bold and modern

**Who it suits:** developers, product people and small agencies who want an invoice that
looks current and puts the one number the client acts on (the amount due) in plain view.

**Palette (light)**

| Role      | Hex       | Notes                         |
| --------- | --------- | ----------------------------- |
| Paper     | `#FFFFFF` | White                         |
| Ink       | `#1A1433` | Deep violet ink               |
| Muted     | `#5E5873` | Labels (6.7:1 on white)       |
| Accent    | `#4B2BD9` | Electric violet for the panel |
| On accent | `#FFFFFF` | White on the panel (7.9:1)    |
| Rule      | `#DAD6E8` | Lavender-grey rules           |

**Palette (dark variant):** paper `#14111F`, ink `#ECE9F5`, muted `#A49EB8`, accent
`#7B63FF` with `#0E0A1F` text on it (4.7:1), rules `#2E2942`, surface `#1E1A2C`.

**Type:** Outfit (a geometric sans) for everything: bold for the title and the amount,
regular for text.

**Layout**

```
┌───────────────────────────┬──────────────────┐ ← panel runs to the
│ [logo] Northwind Studio   │ Amount due       │   top and right edges
│                           │ $8,122.50        │
│ Invoice                   │ Due 19 Jan 2027  │
│ INV-2027-002              │                  │
│                           │ ──────────────── │
│                           │ Issued   5 Jan   │
│                           │ Terms    Net 14  │
├───────────────────────────┴──────────────────┤
│ From              Billed to                  │
│ …                 …                          │
│ Description                  Qty  Rate Amount│
│ ──────────────────────────────────────────── │
│ …                                            │
│ Payment details              Total due  …    │
└──────────────────────────────────────────────┘
```

**Memorable element:** the tall violet panel that holds the amount due and the dates. When it
touches the top or right margin it runs off the page edge. Large amounts shrink to fit the
panel instead of overflowing it.

**Review against the generic defaults.** The obvious "bold" choice is a near-black page with
an acid-green highlight; this stays a light page with one saturated block. The panel is a
single flat colour with no gradient, shadow or rounded corners, and it is the only place the
accent appears, so the rest of the page can stay quiet.

New library pieces: the `panel` variant of `amountDue` (props `showMeta`, `minHeight`,
`bleed`).

---

## Library changes that help every template

- A cell whose content components are all empty (for example payment details on a document
  that has none) is dropped, so its dividers and spacers no longer stand alone. This fixed a
  lone rule in Grid.
- Long e-mail addresses (over 28 characters) may wrap after "@" and after dots before it, so
  they stay inside narrow columns. This fixed an overlap in Margin and Ledger.

## Checks

- `design.Validate` reports no errors and no warnings for all six (`TestBuiltinsAreValid`).
- `TestBuiltinsHaveDistinctLayouts` fails if two templates share a layout skeleton.
- Visual regression: `apps/api/internal/render/golden_test.go` renders every template ×
  {short, long, missing} × {A4, Letter}, plus each dark variant, at 40 PPI and compares the
  results with `apps/api/internal/render/testdata/golden/`. After an intended change, run
  `go test ./internal/render -run Golden -update` and review the new images before committing.
- The `missing` sample (`apps/api/internal/document/samples/missing.json`) has no logo,
  payment details, notes or tax IDs, a very long client name and address, and 0% tax. Every
  template must render it on one page (`TestMissingFieldsFixture`).

---

## Editing beyond templates (Level B), design files and versions

- **Layout:** Design Studio's Layout tab edits the 12-column grid: reorder and remove rows,
  change a cell's width and empty columns before it, reorder cells, set vertical alignment and
  spacing, move a component to another cell or a new row, and add any registry component.
  Required components (line items, totals) can't be removed.
- **Style overrides** (`components.<id>.style`): text colour and background (theme tokens, so
  dark variants still apply), padding, alignment and text scale. Text on the override
  background is checked like the theme: below 3:1 and below 4.5:1 are both warnings. Low
  contrast never blocks your own design (preview, PDF and saving all work), but designs the AI
  proposes must reach 3:1, and it retries when they don't.
- **Background shapes** (`decorations`): rectangles, circles (fill and/or outline) and lines,
  drawn in the page background behind all content, on every page or the first only. Validation
  warns when a shape behind the content area leaves text below 4.5:1 (muted text below 3:1),
  when a shape at 50% opacity or more covers 25% or more of the content area, and when a shape
  is off the page or invisible.
- **Design files:** Export downloads the current spec (unsaved edits included) as
  `<name>.invoice-design.json`. Import (`POST /api/v1/design/templates/import`) accepts up to
  256 KB, checks `specVersion`, the JSON schema (no unknown fields) and `design.Validate`, then
  saves a new template. Files are data only; nothing in them is run.
- **Versions:** every save of a saved template is a version
  (`GET /api/v1/design/templates/{id}/versions`, `.../versions/{version}`). Restoring
  (`POST .../versions/{version}/restore`) saves the old design as a new version; history is
  never rewritten.
