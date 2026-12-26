// Shared helpers for the Invoice Studio Typst library.
//
// Rules for this library:
// - User data is only ever read from data.json; it is never evaluated as code.
// - Typst does no financial maths. Every amount arrives pre-calculated and
//   pre-formatted by the Go backend.

// Marks an element's position so the backend can draw selection boxes on the
// preview. Invisible and takes no space.
#let _mark(id, edge) = context [#metadata((id: id, edge: edge, pos: here().position())) <is-el>]

// Wraps a component so its bounding box can be found with `typst eval`.
#let el(id, body) = block(width: 100%, breakable: true, {
  _mark(id, "start")
  block(above: 0pt, below: 0pt, height: 0pt, layout(s => [#metadata((id: id, edge: "width", w: s.width)) <is-el>]))
  body
  _mark(id, "end")
})

// Reads a key from a dictionary, falling back to a default when missing or none.
#let get(dict, key, default: none) = {
  if dict == none { return default }
  let v = dict.at(key, default: none)
  if v == none { default } else { v }
}

// Resolves the design spec into ready-to-use Typst values.
#let tokens(design) = {
  let theme = design.theme
  let c = theme.colors
  let ty = theme.type
  let base = ty.base * 1pt
  let r = ty.scale
  let fonts = theme.fonts
  (
    colors: (
      background: rgb(c.background),
      text: rgb(c.text),
      muted: rgb(c.muted),
      accent: rgb(c.accent),
      on-accent: rgb(c.onAccent),
      rule: rgb(c.rule),
      surface: rgb(c.surface),
    ),
    fonts: (
      heading: fonts.heading,
      body: fonts.body,
      mono: fonts.mono,
      numbers: if get(fonts, "numbers", default: "body") == "mono" { fonts.mono } else { fonts.body },
    ),
    size: (
      small: base / r,
      body: base,
      h3: base * r,
      h2: base * r * r,
      h1: base * r * r * r,
      display: get(ty, "display", default: ty.base * r * r * r * r * r) * 1pt,
    ),
    leading: get(ty, "leading", default: 0.6) * 1em,
    heading-weight: get(ty, "headingWeight", default: "bold"),
    rule: get(theme, "ruleWeight", default: 0.6) * 1pt,
    margins: design.page.margins,
  )
}

// Text in the "numbers" font with tabular figures, so amounts line up in columns.
#let num(t, body) = text(font: t.fonts.numbers, number-width: "tabular", body)

// A small muted label, sentence case.
#let label(t, body) = text(size: t.size.small, fill: t.colors.muted, body)

// Lines of text (address lines etc.) joined with line breaks.
#let lines(items) = {
  let items = items.filter(x => x != none and x != "")
  items.join(linebreak())
}

// Long e-mail addresses have few places to wrap. Allow a break after "@" and
// after dots in the part before it (zero-width spaces); the domain already
// wraps at its hyphens. Short addresses are left untouched.
#let breakable-email(e) = {
  if e == none or e.len() <= 28 or not e.contains("@") { return e }
  let at = e.position("@")
  e.slice(0, at).replace(".", ".\u{200B}") + "@\u{200B}" + e.slice(at + 1)
}
