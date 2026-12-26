// Lays out a document from a design spec and prepared document data.

#import "util.typ": el, get, tokens
#import "components.typ": registry

// Component types that only decorate the content they sit with.
#let _ornaments = ("divider", "spacer")

#let _paper(size) = if size == "letter" { "us-letter" } else { "a4" }

// A colour token name ("accent") or a hex string ("#1F2328").
#let _color(t, value, opacity: 1) = {
  let c = if value.starts-with("#") { rgb(value) } else { t.colors.at(value) }
  if opacity < 1 { c.transparentize(100% - opacity * 100%) } else { c }
}

// Decorations sit in the page background, behind all content.
#let _decoration(t, dec) = {
  let kind = dec.type
  let w = get(dec, "w", default: 10) * 1mm
  let h = get(dec, "h", default: 10) * 1mm
  let op = get(dec, "opacity", default: 1)
  let fill = if get(dec, "fill") != none { _color(t, dec.fill, opacity: op) } else { none }
  // Rectangles and circles may have an outline as well as, or instead of, a fill.
  let outline = if kind != "line" and get(dec, "stroke") != none and get(dec, "thickness", default: 0) > 0 {
    (paint: _color(t, dec.stroke, opacity: op), thickness: dec.thickness * 1pt)
  } else { none }
  let shape = if kind == "rect" {
    rect(width: w, height: h, fill: fill, stroke: outline)
  } else if kind == "circle" {
    ellipse(width: w, height: h, fill: fill, stroke: outline)
  } else if kind == "line" {
    line(length: w, angle: get(dec, "angle", default: 0) * 1deg, stroke: (paint: _color(t, get(dec, "stroke", default: "rule"), opacity: op), thickness: get(dec, "thickness", default: 1) * 1pt))
  } else if kind == "image" {
    image((t.asset)(dec.src), width: w, height: h)
  }
  place(top + left, dx: get(dec, "x", default: 0) * 1mm, dy: get(dec, "y", default: 0) * 1mm, shape)
}

// Per-component style overrides (spec: components.<id>.style). Colours and
// text sizes are applied by handing the component adjusted tokens, so every
// component honours them without knowing about overrides.
#let _style-tokens(t, cfg) = {
  let st = get(cfg, "style", default: (:))
  if st.len() == 0 { return t }
  let colors = t.colors
  let c = get(st, "color")
  if c != none {
    let key = if c == "onAccent" { "on-accent" } else { c }
    colors.insert("text", t.colors.at(key))
  }
  let size = t.size
  let k = get(st, "textScale", default: 1)
  if k != 1 {
    for (name, value) in t.size { size.insert(name, value * k) }
  }
  t + (colors: colors, size: size)
}

// Background, padding and alignment around a component's content.
#let _style-wrap(t, cfg, body) = {
  let st = get(cfg, "style", default: (:))
  if st.len() == 0 or body == none { return body }
  let a = get(st, "align")
  if a != none {
    body = align(if a == "center" { center } else if a == "right" { right } else { left }, body)
  }
  let f = get(st, "fill")
  let pad = get(st, "padding", default: if f != none { 4 } else { 0 }) * 1mm
  if f != none or pad > 0mm {
    let key = if f == "onAccent" { "on-accent" } else { f }
    body = block(width: 100%, breakable: true, fill: if f != none { t.colors.at(key) }, inset: pad, body)
  }
  body
}

#let _footer(t, data, design) = context {
  let cfg = get(design.page, "footer", default: (:))
  let total = counter(page).final().first()
  let current = counter(page).get().first()
  set text(size: t.size.small, fill: t.colors.muted)
  let numbers = if get(cfg, "pageNumbers", default: true) and total > 1 {
    data.labels.pageOf.replace("{n}", str(current)).replace("{total}", str(total))
  }
  grid(columns: (1fr, auto), column-gutter: 6mm, get(data, "footer", default: ""), numbers)
}

#let render(data, design, asset: p => p) = {
  let t = tokens(design) + (asset: asset)
  let m = design.page.margins
  let decorations = get(design, "decorations", default: ())

  set document(title: data.document.title + " " + data.document.number)
  set page(
    paper: _paper(design.page.size),
    margin: (top: m.top * 1mm, right: m.right * 1mm, bottom: m.bottom * 1mm, left: m.left * 1mm),
    fill: t.colors.background,
    footer: _footer(t, data, design),
    footer-descent: 40%,
    background: context {
      let first = counter(page).get().first() == 1
      for dec in decorations {
        if get(dec, "pages", default: "all") == "all" or first { _decoration(t, dec) }
      }
    },
  )
  set text(font: t.fonts.body, size: t.size.body, fill: t.colors.text, lang: get(data.document, "lang", default: "en"), hyphenate: false)
  set par(leading: t.leading, spacing: 1.1em)
  // All vertical rhythm comes from the spec's gaps, not Typst's default block spacing.
  set block(spacing: 0pt)

  let layout = design.layout
  let ncol = layout.columns
  for (i, row) in layout.rows.enumerate() {
    if i > 0 { v(get(row, "gap", default: 10) * 1mm) }
    let x = 0
    let cells = ()
    for cell in row.cells {
      x += get(cell, "offset", default: 0)
      let gap = get(cell, "gap", default: 8) * 1mm
      let shown = cell.components
        .filter(id => get(design.components.at(id), "visible", default: true))
        .map(id => {
          let cfg = design.components.at(id)
          let st = _style-tokens(t, cfg)
          let c = get(cfg, "style", default: (:)).at("color", default: none)
          let body = (registry.at(cfg.type))(st, data, cfg)
          if body != none and c != none { body = text(fill: st.colors.text, body) }
          (id: id, type: cfg.type, body: _style-wrap(t, cfg, body))
        })
      // A cell whose content is all empty (say, payment details on a document
      // without any) is dropped, so its dividers and spacers don't stand alone.
      let content = shown.filter(c => c.type not in _ornaments)
      if content.len() > 0 and content.all(c => c.body == none) {
        shown = ()
      }
      let parts = shown.map(c => el(c.id, c.body))
      let valign = if get(cell, "align", default: "top") == "bottom" { bottom } else { top }
      cells.push(grid.cell(x: x, y: 0, colspan: cell.span, align: left + valign, parts.join(v(gap))))
      x += cell.span
    }
    grid(columns: (1fr,) * ncol, column-gutter: layout.gutter * 1mm, ..cells)
  }
}
