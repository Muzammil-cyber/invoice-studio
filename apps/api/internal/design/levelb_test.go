package design

import (
	"strings"
	"testing"
)

func f64(v float64) *float64 { return &v }

// issuesAt returns the messages of issues with the given severity whose path
// starts with prefix.
func issuesAt(is []Issue, sev Severity, prefix string) []string {
	var out []string
	for _, i := range is {
		if i.Severity == sev && strings.HasPrefix(i.Path, prefix) {
			out = append(out, i.Message)
		}
	}
	return out
}

func TestDecorationChecks(t *testing.T) {
	grid, _ := Builtin("grid") // A4, margins 16/16/18/16, white paper, black text
	cases := []struct {
		name string
		dec  Decoration
		size string
		sev  Severity
		want string // substring of one message; "" means no issue at all
	}{
		{"faint tint behind content is fine", Decoration{Type: "rect", X: 20, Y: 40, W: 150, H: 200, Fill: "accent", Opacity: f64(0.06)}, "a4", "", ""},
		{"strong shape in the margin is fine", Decoration{Type: "rect", X: 0, Y: 0, W: 210, H: 10, Fill: "accent"}, "a4", "", ""},
		{"dark shape behind text hurts contrast", Decoration{Type: "rect", X: 20, Y: 40, W: 40, H: 40, Fill: "text", Opacity: f64(0.8)}, "a4", SeverityWarning, "contrast"},
		{"big strong light shape covers content", Decoration{Type: "rect", X: 0, Y: 0, W: 210, H: 297, Fill: "surface"}, "a4", SeverityWarning, "covers 100% of the content area"},
		{"big strong circle counts its area", Decoration{Type: "circle", X: 16, Y: 16, W: 178, H: 263, Fill: "surface"}, "a4", SeverityWarning, "covers 79% of the content area"},
		{"same shape at low opacity is fine", Decoration{Type: "rect", X: 0, Y: 0, W: 210, H: 297, Fill: "surface", Opacity: f64(0.4)}, "a4", "", ""},
		{"off the page", Decoration{Type: "rect", X: 250, Y: 10, W: 20, H: 20, Fill: "accent"}, "a4", SeverityWarning, "outside the page"},
		{"off a letter page only", Decoration{Type: "line", X: 20, Y: 285, W: 50, Stroke: "accent", Thickness: 1}, "letter", SeverityWarning, "outside the page"},
		{"line on an A4 page", Decoration{Type: "line", X: 20, Y: 285, W: 50, Stroke: "accent", Thickness: 1}, "a4", "", ""},
		{"no size", Decoration{Type: "rect", X: 10, Y: 10, Fill: "accent"}, "a4", SeverityError, "give it a width"},
		{"no height", Decoration{Type: "circle", X: 10, Y: 10, W: 10, Fill: "accent"}, "a4", SeverityError, "give it a height"},
		{"no length", Decoration{Type: "line", X: 10, Y: 10}, "a4", SeverityError, "give the line a length"},
		{"invisible", Decoration{Type: "rect", X: 10, Y: 10, W: 10, H: 10}, "a4", SeverityWarning, "invisible"},
		{"outline only is fine", Decoration{Type: "circle", X: 20, Y: 40, W: 80, H: 80, Stroke: "accent", Thickness: 1}, "a4", "", ""},
		{"bad colour", Decoration{Type: "rect", X: 10, Y: 10, W: 10, H: 10, Fill: "red"}, "a4", SeverityError, "not a colour token"},
		{"hex colours are blended too", Decoration{Type: "rect", X: 20, Y: 40, W: 60, H: 60, Fill: "#000000", Opacity: f64(0.9)}, "a4", SeverityWarning, "contrast"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := grid
			s.Page.Size = c.size
			s.Decorations = []Decoration{c.dec}
			is := Validate(s)
			got := append(issuesAt(is, SeverityError, "decorations"), issuesAt(is, SeverityWarning, "decorations")...)
			if c.want == "" {
				if len(got) > 0 {
					t.Fatalf("want no issues, got %v", got)
				}
				return
			}
			msgs := issuesAt(is, c.sev, "decorations")
			if !strings.Contains(strings.Join(msgs, "\n"), c.want) {
				t.Fatalf("want %s containing %q, got %v", c.sev, c.want, got)
			}
		})
	}
}

// The dark variant is checked too: a shape fine on white can hide light text.
func TestDecorationChecksDarkVariant(t *testing.T) {
	spec, _ := Builtin("spec")
	if !spec.HasDark() {
		t.Skip("spec has no dark variant")
	}
	spec.Decorations = []Decoration{{Type: "rect", X: 20, Y: 40, W: 60, H: 60, Fill: "#FFFFFF", Opacity: f64(0.9)}}
	if msgs := issuesAt(Validate(spec), SeverityWarning, "decorations[0]"); len(msgs) == 0 {
		t.Fatal("want a contrast warning for a white shape behind the dark variant's light text")
	}
}

func TestStyleOverrideChecks(t *testing.T) {
	grid, _ := Builtin("grid")
	withStyle := func(id string, st ComponentStyle) Spec {
		s := grid
		s.Components = map[string]Component{}
		for k, v := range grid.Components {
			s.Components[k] = v
		}
		c := s.Components[id]
		c.Style = &st
		s.Components[id] = c
		return s
	}
	if is := issuesAt(Validate(withStyle("totals", ComponentStyle{Fill: "surface", Padding: f64(4)})), SeverityError, "components.totals"); len(is) > 0 {
		t.Fatalf("surface fill: %v", is)
	}
	if is := issuesAt(Validate(withStyle("totals", ComponentStyle{Fill: "accent", Color: "onAccent"})), SeverityError, "components.totals"); len(is) > 0 {
		t.Fatalf("onAccent on accent: %v", is)
	}
	// Low contrast is the person's call: a warning from Validate, never a block.
	notes := withStyle("notes", ComponentStyle{Fill: "accent"})
	if is := issuesAt(Validate(notes), SeverityError, "components.notes.style"); len(is) > 0 {
		t.Fatalf("low contrast must not block a person's design: %v", is)
	}
	if is := issuesAt(Validate(notes), SeverityWarning, "components.notes.style"); len(is) != 1 || !strings.Contains(is[0], "hard to read") {
		t.Fatalf("low contrast should still be flagged: %v", is)
	}
	// The AI is held to readable colours.
	is := issuesAt(Unreadable(notes), SeverityError, "components.notes.style")
	if len(is) != 1 || !strings.Contains(is[0], "Text colour “Text” on background “Accent”") || !strings.Contains(is[0], "“Text on accent”") {
		t.Fatalf("black text on ultramarine should fail: %v", is)
	}
	is = issuesAt(Unreadable(withStyle("notes", ComponentStyle{Color: "background"})), SeverityError, "components.notes.style")
	if len(is) != 1 || !strings.Contains(is[0], "at least 3:1") {
		t.Fatalf("white text on white should fail: %v", is)
	}
}
