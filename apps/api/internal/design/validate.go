package design

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
)

// Severity of a validation issue. Errors block saving and rendering;
// warnings are shown to the user.
type Severity string

const (
	SeverityError   Severity = "error"
	SeverityWarning Severity = "warning"
)

type Issue struct {
	Severity Severity `json:"severity" enum:"error,warning"`
	Path     string   `json:"path" doc:"Where in the spec, e.g. layout.rows[2].cells[0]"`
	Message  string   `json:"message"`
}

var hexRe = regexp.MustCompile(hexColor)

// Validate runs the checks that the JSON schema cannot express. The schema
// (field types, ranges, enums) is enforced separately by the API layer.
func Validate(s Spec) []Issue {
	var out []Issue
	add := func(sev Severity, path, format string, args ...any) {
		out = append(out, Issue{Severity: sev, Path: path, Message: fmt.Sprintf(format, args...)})
	}

	if s.SpecVersion != CurrentSpecVersion {
		add(SeverityError, "specVersion", "unsupported spec version %d", s.SpecVersion)
	}

	for _, f := range []struct{ path, name string }{
		{"theme.fonts.heading", s.Theme.Fonts.Heading},
		{"theme.fonts.body", s.Theme.Fonts.Body},
		{"theme.fonts.mono", s.Theme.Fonts.Mono},
	} {
		if !slices.Contains(BundledFonts, f.name) {
			add(SeverityError, f.path, "font %q is not available", f.name)
		}
	}

	// Components: known type, allowed variant, known props in range.
	for id, c := range s.Components {
		path := "components." + id
		ct, ok := registryByType[c.Type]
		if !ok {
			add(SeverityError, path+".type", "unknown component type %q", c.Type)
			continue
		}
		if c.Variant != "" && !slices.Contains(ct.Variants, c.Variant) {
			add(SeverityError, path+".variant", "%s has no variant %q (allowed: %v)", c.Type, c.Variant, ct.Variants)
		}
		for key, val := range c.Props {
			pk, ok := ct.Props[key]
			if !ok {
				add(SeverityError, path+".props."+key, "%s has no prop %q", c.Type, key)
				continue
			}
			if msg := checkProp(pk, val); msg != "" {
				add(SeverityError, path+".props."+key, "%s", msg)
			}
		}
	}

	// Layout: every reference resolves, each component is placed once,
	// cells fit the grid, flowing components get enough width.
	placed := map[string]int{}
	for ri, row := range s.Layout.Rows {
		used := 0
		for ci, cell := range row.Cells {
			path := fmt.Sprintf("layout.rows[%d].cells[%d]", ri, ci)
			used += cell.Offset + cell.Span
			for _, id := range cell.Components {
				placed[id]++
				c, ok := s.Components[id]
				if !ok {
					add(SeverityError, path, "component %q does not exist", id)
					continue
				}
				ct := registryByType[c.Type]
				if ct.Wide && cell.Span*2 < s.Layout.Columns {
					add(SeverityWarning, path, "%s is in a narrow cell (%d of %d columns); long content may look cramped", id, cell.Span, s.Layout.Columns)
				}
				if c.Type == "masthead" && c.Variant == "band" && ri != 0 {
					add(SeverityError, path, "a band masthead must be in the first row")
				}
			}
		}
		if used > s.Layout.Columns {
			add(SeverityError, fmt.Sprintf("layout.rows[%d]", ri), "cells use %d columns but the grid has %d", used, s.Layout.Columns)
		}
	}
	for id, n := range placed {
		if n > 1 {
			add(SeverityError, "components."+id, "component is placed %d times; place it once", n)
		}
	}
	for id := range s.Components {
		if placed[id] == 0 {
			add(SeverityWarning, "components."+id, "component is not placed in the layout")
		}
	}
	for _, ct := range registry {
		if !ct.Required {
			continue
		}
		found := false
		for id, c := range s.Components {
			if c.Type == ct.Type && c.IsVisible() && placed[id] > 0 {
				found = true
			}
		}
		if !found {
			add(SeverityError, "components", "every invoice needs a visible %s component", ct.Type)
		}
	}

	out = append(out, checkDecorations(s)...)

	out = append(out, contrastIssues(s, SeverityWarning)...)
	return out
}

// contrastIssues checks that text stays readable on its background, in the
// theme, the dark variant and every style override. Below 3:1 is reported with
// severity hard: a warning for people's own designs (the design is theirs to
// keep; the Checks panel still says it's hard to read), an error for designs
// the AI proposes (see Unreadable).
func contrastIssues(s Spec, hard Severity) []Issue {
	var out []Issue
	add := func(sev Severity, path, format string, args ...any) {
		out = append(out, Issue{Severity: sev, Path: path, Message: fmt.Sprintf(format, args...)})
	}
	palettes := []struct {
		path   string
		colors Colors
	}{{"theme.colors", s.Theme.Colors}}
	if s.Variants != nil && s.Variants.Dark != nil {
		palettes = append(palettes, struct {
			path   string
			colors Colors
		}{"variants.dark.colors", s.Variants.Dark.Colors})
	}
	for _, p := range palettes {
		out = append(out, checkContrast(p.path, p.colors, hard)...)
	}

	// Style overrides: text on its own background must stay readable in
	// every colour variant.
	for _, id := range sortedKeys(s.Components) {
		st := s.Components[id].Style
		if st == nil || (st.Color == "" && st.Fill == "") {
			continue
		}
		path := "components." + id + ".style"
		fg, bg := st.Color, st.Fill
		if fg == "" {
			fg = "text"
		}
		if bg == "" {
			bg = "background"
		}
		for _, p := range palettes {
			r, ok := ContrastRatio(p.colors.token(fg), p.colors.token(bg))
			if !ok {
				continue
			}
			where := ""
			if p.path != "theme.colors" {
				where = " in the dark variant"
			}
			pair := fmt.Sprintf("Text colour “%s” on background “%s”", colourLabel(fg), colourLabel(bg))
			switch {
			case r < 3:
				add(hard, path, "%s is hard to read (%.1f:1 contrast%s). Pick colours at least 3:1 apart%s", pair, r, where, contrastHint(fg, bg))
			case r < 4.5:
				add(SeverityWarning, path, "%s is %.1f:1 contrast%s; 4.5:1 or more reads better", pair, r, where)
			}
		}
	}
	return out
}

// Unreadable returns the places where text falls below 3:1 contrast, as
// errors. Designs the AI proposes must pass it; people's own designs only get
// a warning from Validate.
func Unreadable(s Spec) []Issue {
	var out []Issue
	for _, is := range contrastIssues(s, SeverityError) {
		if is.Severity == SeverityError {
			out = append(out, is)
		}
	}
	return out
}

// token returns the hex value of a colour token name, or "" if unknown.
func (c Colors) token(name string) string {
	switch name {
	case "background":
		return c.Background
	case "text":
		return c.Text
	case "muted":
		return c.Muted
	case "accent":
		return c.Accent
	case "onAccent":
		return c.OnAccent
	case "rule":
		return c.Rule
	case "surface":
		return c.Surface
	}
	return ""
}

// PageSizeMM returns the page's width and height in millimetres.
func PageSizeMM(size string) (w, h float64) {
	if size == "letter" {
		return 215.9, 279.4
	}
	return 210, 297
}

// Decorations only make sense as quiet background shapes. The checks below
// keep them from hiding content: a shape behind the content area must leave
// the text readable, and must not cover a large part of it at full strength.
const (
	decorationStrongOpacity = 0.5  // at or above this, a shape counts as full strength
	decorationMaxCover      = 0.25 // share of the content area a strong shape may cover
)

func checkDecorations(s Spec) []Issue {
	var out []Issue
	add := func(sev Severity, path, format string, args ...any) {
		out = append(out, Issue{Severity: sev, Path: path, Message: fmt.Sprintf(format, args...)})
	}
	pw, ph := PageSizeMM(s.Page.Size)
	m := s.Page.Margins
	content := rectMM{m.Left, m.Top, pw - m.Right, ph - m.Bottom}
	palettes := []Colors{s.Theme.Colors}
	if s.HasDark() {
		palettes = append(palettes, s.Variants.Dark.Colors)
	}

	for i, d := range s.Decorations {
		path := fmt.Sprintf("decorations[%d]", i)
		name := fmt.Sprintf("Shape %d", i+1)
		badColor := false
		for _, col := range []string{d.Fill, d.Stroke} {
			if col != "" && !hexRe.MatchString(col) && !slices.Contains(colorTokens, col) {
				add(SeverityError, path, "%q is not a colour token or #RRGGBB; use a token such as accent or a hex colour like #E8EEF7", col)
				badColor = true
			}
		}
		if d.W <= 0 {
			if d.Type == "line" {
				add(SeverityError, path+".w", "%s has no length; give the line a length above 0 mm", name)
			} else {
				add(SeverityError, path+".w", "%s has no width; give it a width above 0 mm", name)
			}
			continue
		}
		if d.Type != "line" && d.H <= 0 {
			add(SeverityError, path+".h", "%s has no height; give it a height above 0 mm", name)
			continue
		}
		box := rectMM{d.X, d.Y, d.X + d.W, d.Y + d.H}
		if d.Type == "line" {
			// A line runs from (x, y) at its angle.
			a := d.Angle * math.Pi / 180
			ex, ey := d.X+d.W*math.Cos(a), d.Y+d.W*math.Sin(a)
			box = rectMM{math.Min(d.X, ex), math.Min(d.Y, ey), math.Max(d.X, ex), math.Max(d.Y, ey)}
			// Give horizontal and vertical lines some thickness so they overlap.
			box.x1, box.y1 = box.x1+0.1, box.y1+0.1
		}
		if box.overlap(rectMM{0, 0, pw, ph}) == 0 {
			add(SeverityWarning, path, "%s is outside the page, so it never shows; move it onto the page or remove it", name)
			continue
		}
		if d.Type == "line" || badColor {
			continue
		}
		if d.Fill == "" {
			if d.Stroke == "" || d.Thickness <= 0 {
				add(SeverityWarning, path+".fill", "%s has no fill or outline, so it is invisible; give it a colour", name)
			}
			continue // an outline alone is too thin to hide text
		}
		area := box.overlap(content)
		if area == 0 {
			continue // in the margins: decorative only
		}
		if d.Type == "circle" {
			area *= math.Pi / 4 // roughly: the ellipse fills π/4 of its box
		}
		opacity := 1.0
		if d.Opacity != nil {
			opacity = *d.Opacity
		}

		worst, reported := 21.0, false
		visible := false
		for _, c := range palettes {
			fill := d.Fill
			if !hexRe.MatchString(fill) {
				fill = c.token(fill)
			}
			shade, ok := blend(fill, c.Background, opacity)
			if !ok {
				continue
			}
			if r, ok := ContrastRatio(shade, c.Background); ok && r > 1.05 {
				visible = true
			}
			for _, fg := range []struct {
				hex  string
				need float64
			}{{c.Text, 4.5}, {c.Muted, 3}} {
				if r, ok := ContrastRatio(fg.hex, shade); ok && r < fg.need && r < worst {
					worst, reported = r, true
				}
			}
		}
		if reported {
			add(SeverityWarning, path, "%s sits behind the content and leaves text at %.1f:1 contrast; lower its opacity, pick a lighter colour or move it into the margins", name, worst)
		}
		if share := area / content.area(); visible && opacity >= decorationStrongOpacity && share >= decorationMaxCover {
			add(SeverityWarning, path, "%s covers %.0f%% of the content area at full strength; set its opacity below %.0f%% or make it smaller", name, share*100, decorationStrongOpacity*100)
		}
	}
	return out
}

type rectMM struct{ x0, y0, x1, y1 float64 }

func (r rectMM) area() float64 { return math.Max(0, r.x1-r.x0) * math.Max(0, r.y1-r.y0) }

func (r rectMM) overlap(o rectMM) float64 {
	return rectMM{math.Max(r.x0, o.x0), math.Max(r.y0, o.y0), math.Min(r.x1, o.x1), math.Min(r.y1, o.y1)}.area()
}

// blend mixes fg over bg at the given opacity and returns #RRGGBB.
func blend(fg, bg string, opacity float64) (string, bool) {
	if !hexRe.MatchString(fg) || !hexRe.MatchString(bg) {
		return "", false
	}
	out := "#"
	for i := 1; i < 7; i += 2 {
		f, _ := strconv.ParseUint(fg[i:i+2], 16, 8)
		b, _ := strconv.ParseUint(bg[i:i+2], 16, 8)
		v := math.Round(float64(f)*opacity + float64(b)*(1-opacity))
		out += fmt.Sprintf("%02X", int(v))
	}
	return out, true
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// HasErrors reports whether any issue is an error.
func HasErrors(issues []Issue) bool {
	return slices.ContainsFunc(issues, func(i Issue) bool { return i.Severity == SeverityError })
}

func checkProp(pk PropKind, val any) string {
	switch pk.Kind {
	case "bool":
		if _, ok := val.(bool); !ok {
			return "must be true or false"
		}
	case "number":
		f, ok := val.(float64)
		if !ok {
			return "must be a number"
		}
		if f < pk.Min || f > pk.Max {
			return fmt.Sprintf("must be between %s and %s", fmtNum(pk.Min), fmtNum(pk.Max))
		}
	case "enum":
		s, ok := val.(string)
		if !ok || !slices.Contains(pk.Values, s) {
			return fmt.Sprintf("must be one of %v", pk.Values)
		}
	}
	return ""
}

func fmtNum(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }

// Contrast rules (WCAG 2.x ratios): body text and labels need 4.5:1;
// below 3:1 is reported with severity hard (see contrastIssues).
func checkContrast(path string, c Colors, hard Severity) []Issue {
	var out []Issue
	pairs := []struct{ fg, bg, name string }{
		{c.Text, c.Background, "text on background"},
		{c.Muted, c.Background, "muted text on background"},
		{c.Text, c.Surface, "text on surface"},
		{c.OnAccent, c.Accent, "text on accent"},
	}
	for _, p := range pairs {
		r, ok := ContrastRatio(p.fg, p.bg)
		if !ok {
			continue // malformed colours are reported by schema validation
		}
		switch {
		case r < 3:
			out = append(out, Issue{hard, path, fmt.Sprintf("%s contrast is %.1f:1, which is hard to read; pick colours at least 3:1 apart", p.name, r)})
		case r < 4.5:
			out = append(out, Issue{SeverityWarning, path, fmt.Sprintf("%s contrast is %.1f:1; 4.5:1 or more reads better", p.name, r)})
		}
	}
	return out
}

// ContrastRatio returns the WCAG contrast ratio between two #RRGGBB colours.
func ContrastRatio(a, b string) (float64, bool) {
	la, ok1 := luminance(a)
	lb, ok2 := luminance(b)
	if !ok1 || !ok2 {
		return 0, false
	}
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05), true
}

func luminance(hex string) (float64, bool) {
	if !hexRe.MatchString(hex) {
		return 0, false
	}
	ch := func(i int) float64 {
		v, _ := strconv.ParseUint(hex[i:i+2], 16, 8)
		s := float64(v) / 255
		if s <= 0.04045 {
			return s / 12.92
		}
		return math.Pow((s+0.055)/1.055, 2.4)
	}
	return 0.2126*ch(1) + 0.7152*ch(3) + 0.0722*ch(5), true
}

// colourLabel names a colour as the Design Studio's menus do.
func colourLabel(c string) string {
	switch c {
	case "text":
		return "Text"
	case "muted":
		return "Secondary text"
	case "accent":
		return "Accent"
	case "onAccent":
		return "Text on accent"
	case "background":
		return "Paper"
	case "surface":
		return "Tint"
	case "rule":
		return "Rules"
	}
	return c // a #RRGGBB value
}

// contrastHint suggests a fix when one is obvious.
func contrastHint(fg, bg string) string {
	if bg == "accent" && fg != "onAccent" {
		return ", for example text colour “Text on accent”"
	}
	return ""
}
