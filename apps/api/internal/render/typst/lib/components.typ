// Invoice Studio component library.
// Each component: (t: tokens, d: document data, cfg: component config) -> content.
// `cfg.variant` picks a structural variant; `cfg.props` holds component options.

#import "util.typ": breakable-email, get, label, lines, num

#let _props(cfg) = get(cfg, "props", default: (:))
#let _variant(cfg, default) = get(cfg, "variant", default: default)
// The alignment a style override asks for ("left", "center", "right"), or default.
#let _style-align(cfg, default) = get(get(cfg, "style", default: (:)), "align", default: default)
#let _side(name) = if name == "right" { right } else if name == "center" { center } else { left }

// ── Title ────────────────────────────────────────────────────────────────────
// plain:   the document title ("Invoice", "Estimate"; set by the backend from
//          document.kind) with the number underneath. All wording comes from the
//          data, so estimates print "Valid until" and "Estimate total".
// display: very large heading set as the page's main graphic element.
#let title(t, d, cfg) = {
  let kind = _variant(cfg, "plain")
  let doc = d.document
  // The title's own align prop wins; otherwise a style override applies.
  set align(_side(get(_props(cfg), "align", default: _style-align(cfg, "left"))))
  if kind == "display" {
    block(text(font: t.fonts.heading, size: t.size.display, weight: t.heading-weight, tracking: -0.035em, top-edge: "bounds", bottom-edge: "baseline", fill: t.colors.text, doc.title))
    block(above: 5mm, text(size: t.size.h3, fill: t.colors.muted, num(t, doc.number)))
  } else {
    text(font: t.fonts.heading, size: t.size.h1, weight: t.heading-weight, fill: t.colors.text, doc.title)
    linebreak()
    text(size: t.size.body, fill: t.colors.muted, num(t, doc.number))
  }
}

// ── Brand ────────────────────────────────────────────────────────────────────
// The logo with the business name beside it, or the name alone as a wordmark.
// `tile` puts the logo on a small paper-coloured tile (used on colour bands).
#let brand(t, d, cfg, fill: none, tile: none) = {
  let p = _props(cfg)
  let b = d.business
  let color = if fill == none { t.colors.text } else { fill }
  let logo = get(b, "logo")
  let use-logo = logo != none and get(p, "useLogo", default: true)
  if not use-logo {
    return text(font: t.fonts.heading, size: t.size.h2, weight: t.heading-weight, fill: color, b.name)
  }
  let img = image((t.asset)(logo), height: get(p, "logoHeight", default: 14) * 1mm)
  if tile != none { img = box(fill: tile, inset: 1.6mm, radius: 1.2mm, img) }
  if get(p, "showName", default: true) {
    grid(
      columns: 2,
      column-gutter: 3mm,
      align: horizon,
      img,
      text(font: t.fonts.heading, size: t.size.h3, weight: t.heading-weight, fill: color, b.name),
    )
  } else {
    img
  }
}

// ── Masthead ─────────────────────────────────────────────────────────────────
// split: brand on the left, title on the right.
// band:  the same, on an accent band that bleeds to the page edges (first row only).
#let masthead(t, d, cfg) = {
  let kind = _variant(cfg, "split")
  let doc = d.document
  let on-band = kind == "band"
  let fg = if on-band { t.colors.on-accent } else { t.colors.text }
  let sub = if on-band { t.colors.on-accent.transparentize(25%) } else { t.colors.muted }
  let row = grid(
    columns: (1fr, auto),
    align: (left + bottom, right + bottom),
    brand(t, d, cfg, fill: fg, tile: if on-band and get(_props(cfg), "logoTile", default: true) { t.colors.background }),
    {
      set align(right)
      text(font: t.fonts.heading, size: t.size.h2, weight: t.heading-weight, fill: fg, doc.title)
      linebreak()
      text(size: t.size.body, fill: sub, num(t, doc.number))
    },
  )
  if on-band {
    let m = t.margins
    block(
      width: 100%,
      fill: t.colors.accent,
      outset: (left: m.left * 1mm, right: m.right * 1mm, top: m.top * 1mm),
      inset: (bottom: 7mm),
      row,
    )
  } else {
    row
  }
}

// ── Party (business or client) ──────────────────────────────────────────────
// hero (client only): the company, or the client's name, set as a large
// headline in the heading font; the contact details sit in two columns below.
#let _party-hero(t, d, cfg, x) = {
  let p = _props(cfg)
  if get(p, "showLabel", default: true) {
    label(t, d.labels.billedTo)
    v(2.5mm, weak: true)
  }
  let company = get(x, "company", default: "")
  let headline = if company != "" { company } else { x.name }
  let set-headline(size) = text(
    font: t.fonts.heading,
    size: size,
    weight: t.heading-weight,
    tracking: -0.015em,
    top-edge: "cap-height",
    bottom-edge: "descender",
    fill: t.colors.at(get(p, "color", default: "text")),
    headline,
  )
  // Very long names shrink (to at most half size) so they stay within about
  // two lines instead of taking over the page.
  let full = get(p, "size", default: 40) * 1pt
  layout(s => {
    let w = measure(set-headline(full)).width
    let size = if w > s.width * 1.8 { calc.max(full * 0.5, full * (s.width * 1.8 / w)) } else { full }
    block(par(leading: 0.08em, set-headline(size)))
  })
  let who = (if company != "" { x.name },) + get(x, "lines", default: ())
  let reach = (breakable-email(get(x, "email")), get(x, "taxId"))
  let filled(xs) = xs.filter(r => r != none and r != "")
  if filled(who).len() + filled(reach).len() > 0 {
    block(above: 4mm, grid(
      columns: (1fr, 1fr),
      column-gutter: 6mm,
      text(fill: t.colors.muted, lines(who)),
      text(fill: t.colors.muted, lines(reach)),
    ))
  }
}

#let party(t, d, cfg, who) = {
  let p = _props(cfg)
  let x = d.at(who)
  if who == "client" and _variant(cfg, "plain") == "hero" {
    return _party-hero(t, d, cfg, x)
  }
  let heading = if who == "business" { d.labels.from } else { d.labels.billedTo }
  if get(p, "showLabel", default: true) {
    label(t, heading)
    v(0.5em, weak: true)
  }
  if who == "client" and get(x, "company") != none {
    text(weight: "bold", x.company)
    linebreak()
    text(x.name)
  } else {
    text(weight: "bold", x.name)
  }
  let rest = get(x, "lines", default: ()) + (breakable-email(get(x, "email")), get(x, "taxId"))
  if rest.filter(r => r != none and r != "").len() > 0 {
    linebreak()
    text(fill: t.colors.muted, lines(rest))
  }
}
#let business(t, d, cfg) = party(t, d, cfg, "business")
#let client(t, d, cfg) = party(t, d, cfg, "client")

// ── Meta (dates, terms, references) ─────────────────────────────────────────
// stack:  label above value, one per line.
// inline: label left, value right.
// cells:  a row of tinted cells (props.columns, default 4).
// columns: label above value in plain columns (props.columns, default 4).
// ledger: a ruled table, label left and value right.
#let meta(t, d, cfg) = {
  let kind = _variant(cfg, "stack")
  let items = d.meta
  if kind == "inline" {
    grid(
      columns: (1fr, auto),
      row-gutter: 0.75em,
      ..items.map(i => (label(t, i.label), num(t, i.value))).flatten(),
    )
  } else if kind == "columns" {
    // One column per item, label above value, no fills or rules.
    let n = calc.min(items.len(), get(_props(cfg), "columns", default: 4))
    if n == 0 { return }
    grid(
      columns: (1fr,) * n,
      column-gutter: 5mm,
      row-gutter: 4mm,
      ..items.map(i => { label(t, i.label); linebreak(); num(t, i.value) }),
    )
  } else if kind == "ledger" {
    // A ruled box: label left, value right, a rule between rows.
    if items.len() == 0 { return }
    table(
      columns: (1fr, auto),
      inset: (x: 3mm, y: 2.2mm),
      align: (left + horizon, right + horizon),
      stroke: (x, y) => (
        top: if y == 0 { (paint: t.colors.text, thickness: t.rule * 1.6) } else { (paint: t.colors.rule, thickness: t.rule) },
        bottom: if y == items.len() - 1 { (paint: t.colors.text, thickness: t.rule * 1.6) } else { none },
      ),
      ..items.map(i => (label(t, i.label), num(t, i.value))).flatten(),
    )
  } else if kind == "cells" {
    let n = get(_props(cfg), "columns", default: 4)
    grid(
      columns: (1fr,) * n,
      column-gutter: 1.2mm,
      row-gutter: 1.2mm,
      ..items.map(i => block(
        width: 100%,
        fill: t.colors.surface,
        inset: (x: 3mm, y: 2.6mm),
        { label(t, i.label); linebreak(); text(weight: "bold", num(t, i.value)) },
      )),
    )
  } else {
    for (k, i) in items.enumerate() {
      if k > 0 { v(0.9em, weak: true) }
      label(t, i.label)
      linebreak()
      num(t, i.value)
    }
  }
}

// ── Amount due ───────────────────────────────────────────────────────────────
// display: the amount due set very large in the accent colour.
// compact: label and amount on one line.
// panel:   a solid accent block holding the amount, its note and (props.showMeta)
//          the dates and terms. Placed at the top of the page it bleeds to the
//          top edge, and at the right of the grid to the right edge (props.bleed).
#let _amount-panel(t, d, cfg) = {
  let p = _props(cfg)
  let due = d.amountDue
  let fg = t.colors.on-accent
  let soft = fg.transparentize(28%)
  let figure(size) = text(font: t.fonts.heading, size: size, weight: t.heading-weight, tracking: -0.02em, top-edge: "bounds", bottom-edge: "baseline", fill: fg, num(t, due.value))
  // The figure shrinks to fit narrow panels rather than overflowing them.
  let body(inner) = {
    let size = t.size.display * 0.62
    let w = measure(figure(size)).width
    if w > inner { size = size * (inner / w) }
    block(text(fill: soft, due.label))
    block(above: 3mm, figure(size))
    if get(due, "note") != none {
      block(above: 3mm, text(fill: fg, due.note))
    }
    if get(p, "showMeta", default: false) and d.meta.len() > 0 {
      v(1fr)
      block(above: 8mm, grid(
        columns: (auto, 1fr),
        row-gutter: 0.8em,
        column-gutter: 6mm,
        grid.hline(stroke: (paint: soft, thickness: t.rule)),
        grid.cell(colspan: 2, v(0.1em)),
        ..d.meta.map(i => (text(fill: soft, i.label), text(fill: fg, num(t, i.value)))).flatten(),
      ))
    }
  }
  let m = t.margins
  let min-h = get(p, "minHeight", default: 0) * 1mm
  let pad = 7mm
  context {
    let pos = here().position()
    let bleed = get(p, "bleed", default: true)
    let top = bleed and pos.page == 1 and calc.abs((pos.y - m.top * 1mm).pt()) < 0.5
    layout(size => {
      let right = bleed and calc.abs((page.width - m.right * 1mm - pos.x - size.width).pt()) < 0.5
      let inner = size.width - 2 * pad
      let natural = measure(block(width: inner, body(inner))).height + 2 * pad
      block(
        width: 100%,
        height: calc.max(min-h, natural),
        fill: t.colors.accent,
        outset: (top: if top { m.top * 1mm } else { 0pt }, right: if right { m.right * 1mm } else { 0pt }),
        inset: pad,
        body(inner),
      )
    })
  }
}

#let amount-due(t, d, cfg) = {
  let kind = _variant(cfg, "display")
  let due = d.amountDue
  if kind == "panel" { return _amount-panel(t, d, cfg) }
  if kind == "compact" {
    grid(columns: (1fr, auto), align: (left + horizon, right + horizon),
      label(t, due.label),
      text(size: t.size.h2, weight: "bold", fill: t.colors.accent, num(t, due.value)))
  } else {
    block(label(t, due.label))
    block(above: 2.5mm, text(font: t.fonts.heading, size: t.size.display * 0.72, weight: t.heading-weight, tracking: -0.02em, top-edge: "bounds", bottom-edge: "baseline", fill: t.colors.accent, num(t, due.value)))
    if get(due, "note") != none {
      block(above: 3mm, text(fill: t.colors.muted, due.note))
    }
  }
}

// ── Line items ───────────────────────────────────────────────────────────────
// minimal: one strong rule under the header and one under the last row.
// ruled:   a light rule between every row.
// striped: alternate rows tinted, no rules.
// ledger:  an accounting ruling: a tinted header over a strong accent rule,
//          light rules between rows and between columns.
// props.numbered adds a line-number column. The header repeats on every page.
#let line-items(t, d, cfg) = {
  let kind = _variant(cfg, "minimal")
  let p = _props(cfg)
  let show-qty = get(p, "showQuantity", default: true)
  let numbered = get(p, "numbered", default: false)
  let L = d.labels
  let striped = kind == "striped"
  let ledger = kind == "ledger"
  let pad-x = if striped or ledger { 2.4mm } else { 0pt }
  let off = if numbered { 1 } else { 0 }

  let head = if show-qty { (L.description, L.quantity, L.unitPrice, L.amount) } else { (L.description, L.amount) }
  let cols = if show-qty { (1fr, auto, auto, auto) } else { (1fr, auto) }
  if numbered {
    head = ("",) + head
    cols = (auto,) + cols
  }
  let n = cols.len()

  let rows = d.items.enumerate().map(((k, it)) => {
    let desc = {
      it.description
      if get(it, "detail") != none {
        linebreak()
        text(size: t.size.small, fill: t.colors.muted, it.detail)
      }
    }
    let qty = num(t, if get(it, "unit") != none { it.quantity + " " + it.unit } else { it.quantity })
    let cells = if show-qty { (desc, qty, num(t, it.unitPrice), num(t, it.amount)) } else { (desc, num(t, it.amount)) }
    if numbered { (text(fill: t.colors.muted, num(t, str(k + 1))),) + cells } else { cells }
  }).flatten()

  let strong-rule = (paint: t.colors.text, thickness: t.rule * 1.6)
  let light-rule = (paint: t.colors.rule, thickness: t.rule)
  let gap = if ledger { 2.6mm } else { 5mm }

  table(
    columns: cols,
    align: (x, y) => if x == off { left + top } else { right + top },
    inset: (x, y) => (
      left: if x == 0 { pad-x } else if ledger { gap } else if x == off { 4mm } else { gap },
      right: if x == n - 1 { pad-x } else if ledger { gap } else { 0pt },
      y: if striped { 2.6mm } else { 2.4mm },
    ),
    stroke: (x, y) => {
      let s = (:)
      if y == 0 {
        if ledger { s.top = light-rule }
        s.bottom = if striped or ledger { (paint: t.colors.accent, thickness: t.rule * 1.6) } else { strong-rule }
      } else if kind == "ruled" or ledger {
        s.bottom = light-rule
      }
      if ledger and x > 0 { s.left = light-rule }
      s
    },
    fill: (x, y) => if striped and y > 0 and calc.even(y) { t.colors.surface } else if ledger and y == 0 { t.colors.surface } else { none },
    table.header(repeat: true, ..head.map(h => text(size: t.size.small, fill: t.colors.muted, h))),
    ..rows,
    ..if kind == "minimal" { (table.hline(stroke: light-rule),) } else { () },
  )
}

// ── Totals ───────────────────────────────────────────────────────────────────
// stack: right-aligned rows, total emphasised under a rule.
// boxed: rows inside a tinted box.
// band:  the total sits on an accent band.
// ledger: a rule above the total and a double rule under its figure.
#let totals(t, d, cfg) = {
  let kind = _variant(cfg, "stack")
  let p = _props(cfg)
  let w = get(p, "width", default: 55) * 1%
  let tot = d.totals
  let rows = grid(
    columns: (1fr, auto),
    row-gutter: 0.8em,
    column-gutter: 6mm,
    ..tot.rows.map(r => (text(fill: t.colors.muted, r.label), num(t, r.value))).flatten(),
  )
  let total-row(fg) = grid(
    columns: (1fr, auto),
    align: (left + horizon, right + horizon),
    column-gutter: 6mm,
    text(weight: "bold", fill: fg, tot.total.label),
    text(size: t.size.h3, weight: "bold", fill: fg, num(t, tot.total.value)),
  )
  let body = if kind == "ledger" {
    // Accounting style: a single rule above the total, a double rule under its figure.
    let figure = text(size: t.size.h3, weight: "bold", top-edge: "bounds", num(t, tot.total.value))
    rows
    v(0.9em)
    line(length: 100%, stroke: (paint: t.colors.text, thickness: t.rule))
    v(0.6em)
    grid(
      columns: (1fr, auto),
      align: (left + top, right + top),
      column-gutter: 6mm,
      text(weight: "bold", top-edge: "bounds", tot.total.label),
      context {
        let w = measure(figure).width
        let r = line(length: w, stroke: (paint: t.colors.text, thickness: t.rule * 1.2))
        stack(dir: ttb, figure, v(1.6mm), r, v(1.2pt), r)
      },
    )
  } else if kind == "boxed" {
    block(width: 100%, fill: t.colors.surface, inset: 4mm, {
      rows
      v(0.9em)
      line(length: 100%, stroke: (paint: t.colors.rule, thickness: t.rule))
      v(0.6em)
      total-row(t.colors.text)
    })
  } else if kind == "band" {
    rows
    v(0.9em)
    block(width: 100%, fill: t.colors.accent, inset: (x: 3mm, y: 3mm), total-row(t.colors.on-accent))
  } else {
    rows
    v(0.9em)
    line(length: 100%, stroke: (paint: t.colors.text, thickness: t.rule * 1.6))
    v(0.6em)
    total-row(t.colors.text)
  }
  // The totals block sits at the right of its cell unless a style override moves it.
  align(_side(_style-align(cfg, "right")), block(width: w, align(left, body)))
}

// ── Payment instructions ────────────────────────────────────────────────────
#let payment(t, d, cfg) = {
  let pay = get(d, "payment")
  if pay == none { return }
  label(t, pay.title)
  v(0.5em, weak: true)
  if _variant(cfg, "table") == "stack" {
    for (k, l) in pay.lines.enumerate() {
      if k > 0 { v(0.7em, weak: true) }
      text(size: t.size.small, fill: t.colors.muted, l.label)
      linebreak()
      num(t, l.value)
    }
    return
  }
  grid(
    columns: (auto, 1fr),
    column-gutter: 4mm,
    row-gutter: 0.55em,
    ..pay.lines.map(l => (text(fill: t.colors.muted, l.label), num(t, l.value))).flatten(),
  )
}

// ── Notes ────────────────────────────────────────────────────────────────────
#let notes(t, d, cfg) = {
  let n = get(d, "notes")
  if n == none or n == "" { return }
  label(t, d.labels.notes)
  v(0.5em, weak: true)
  block(width: 100%, n)
}

// ── Generic pieces ───────────────────────────────────────────────────────────
#let divider(t, d, cfg) = {
  let p = _props(cfg)
  let stroke = (paint: t.colors.at(get(p, "color", default: "rule")), thickness: get(p, "weight", default: 1) * t.rule)
  if get(p, "double", default: false) {
    stack(dir: ttb, spacing: calc.max(1.4pt, stroke.thickness), line(length: 100%, stroke: stroke), line(length: 100%, stroke: stroke))
  } else {
    line(length: 100%, stroke: stroke)
  }
}
#let spacer(t, d, cfg) = v(get(_props(cfg), "height", default: 6) * 1mm)

// Registry: component type -> function. The backend validates types against
// the same list (apps/api/internal/design).
#let registry = (
  title: title,
  brand: brand,
  masthead: masthead,
  business: business,
  client: client,
  meta: meta,
  amountDue: amount-due,
  lineItems: line-items,
  totals: totals,
  payment: payment,
  notes: notes,
  divider: divider,
  spacer: spacer,
)
