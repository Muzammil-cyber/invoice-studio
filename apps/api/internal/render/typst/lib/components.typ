// Invoice Studio component library.
// Each component: (t: tokens, d: document data, cfg: component config) -> content.
// `cfg.variant` picks a structural variant; `cfg.props` holds component options.

#import "util.typ": get, label, lines, num

#let _props(cfg) = get(cfg, "props", default: (:))
#let _variant(cfg, default) = get(cfg, "variant", default: default)

// ── Title ────────────────────────────────────────────────────────────────────
// plain:   "Invoice" heading with the number underneath.
// display: very large heading set as the page's main graphic element.
#let title(t, d, cfg) = {
  let kind = _variant(cfg, "plain")
  let doc = d.document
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
#let party(t, d, cfg, who) = {
  let p = _props(cfg)
  let x = d.at(who)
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
  let rest = get(x, "lines", default: ()) + (get(x, "email"), get(x, "taxId"))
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
#let meta(t, d, cfg) = {
  let kind = _variant(cfg, "stack")
  let items = d.meta
  if kind == "inline" {
    grid(
      columns: (1fr, auto),
      row-gutter: 0.75em,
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
#let amount-due(t, d, cfg) = {
  let kind = _variant(cfg, "display")
  let due = d.amountDue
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
// The header repeats on every page.
#let line-items(t, d, cfg) = {
  let kind = _variant(cfg, "minimal")
  let p = _props(cfg)
  let show-qty = get(p, "showQuantity", default: true)
  let L = d.labels
  let striped = kind == "striped"
  let pad-x = if striped { 2.4mm } else { 0pt }

  let head = if show-qty { (L.description, L.quantity, L.unitPrice, L.amount) } else { (L.description, L.amount) }
  let cols = if show-qty { (1fr, auto, auto, auto) } else { (1fr, auto) }
  let n = cols.len()

  let rows = d.items.map(it => {
    let desc = {
      it.description
      if get(it, "detail") != none {
        linebreak()
        text(size: t.size.small, fill: t.colors.muted, it.detail)
      }
    }
    let qty = num(t, if get(it, "unit") != none { it.quantity + " " + it.unit } else { it.quantity })
    if show-qty { (desc, qty, num(t, it.unitPrice), num(t, it.amount)) } else { (desc, num(t, it.amount)) }
  }).flatten()

  let strong-rule = (paint: t.colors.text, thickness: t.rule * 1.6)
  let light-rule = (paint: t.colors.rule, thickness: t.rule)

  table(
    columns: cols,
    align: (x, y) => if x == 0 { left + top } else { right + top },
    inset: (x, y) => (
      left: if x == 0 { pad-x } else { 5mm },
      right: if x == n - 1 { pad-x } else { 0pt },
      y: if striped { 2.6mm } else { 2.4mm },
    ),
    stroke: (x, y) => {
      if kind == "minimal" and y == 0 { (bottom: strong-rule) }
      else if kind == "ruled" and y == 0 { (bottom: strong-rule) }
      else if kind == "striped" and y == 0 { (bottom: (paint: t.colors.accent, thickness: t.rule * 1.6)) }
      else if kind == "ruled" and y > 0 { (bottom: light-rule) }
      else { none }
    },
    fill: (x, y) => if striped and y > 0 and calc.even(y) { t.colors.surface } else { none },
    table.header(repeat: true, ..head.map(h => text(size: t.size.small, fill: t.colors.muted, h))),
    ..rows,
    ..if kind == "minimal" { (table.hline(stroke: light-rule),) } else { () },
  )
}

// ── Totals ───────────────────────────────────────────────────────────────────
// stack: right-aligned rows, total emphasised under a rule.
// boxed: rows inside a tinted box.
// band:  the total sits on an accent band.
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
  let body = if kind == "boxed" {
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
  align(right, block(width: w, align(left, body)))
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
  line(length: 100%, stroke: (paint: t.colors.at(get(p, "color", default: "rule")), thickness: get(p, "weight", default: 1) * t.rule))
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
