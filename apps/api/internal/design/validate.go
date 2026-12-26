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

	for i, d := range s.Decorations {
		for _, col := range []string{d.Fill, d.Stroke} {
			if col != "" && !hexRe.MatchString(col) && !slices.Contains(colorTokens, col) {
				add(SeverityError, fmt.Sprintf("decorations[%d]", i), "%q is not a colour token or #RRGGBB", col)
			}
		}
	}

	out = append(out, checkContrast("theme.colors", s.Theme.Colors)...)
	if s.Variants != nil && s.Variants.Dark != nil {
		out = append(out, checkContrast("variants.dark.colors", s.Variants.Dark.Colors)...)
	}
	return out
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
// below 3:1 is an error because the document becomes hard to read.
func checkContrast(path string, c Colors) []Issue {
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
			out = append(out, Issue{SeverityError, path, fmt.Sprintf("%s contrast is %.1f:1; it must be at least 3:1", p.name, r)})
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
