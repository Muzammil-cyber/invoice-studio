package design

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func TestBuiltinsAreValid(t *testing.T) {
	if len(Builtins()) < 6 {
		t.Fatalf("expected at least 6 built-in templates, got %d", len(Builtins()))
	}
	for _, s := range Builtins() {
		for _, is := range Validate(s) {
			t.Errorf("%s: %s %s: %s", s.ID, is.Severity, is.Path, is.Message)
		}
	}
}

// The Typst registry and the Go registry must list the same component types.
func TestRegistryMatchesTypst(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("..", "render", "typst", "lib", "components.typ"))
	if err != nil {
		t.Fatal(err)
	}
	block := string(src)[strings.Index(string(src), "#let registry = ("):]
	var typst []string
	for _, m := range regexp.MustCompile(`(?m)^\s+(\w+): [\w-]+,$`).FindAllStringSubmatch(block, -1) {
		typst = append(typst, m[1])
	}
	var goTypes []string
	for _, c := range Registry() {
		goTypes = append(goTypes, c.Type)
	}
	slices.Sort(typst)
	slices.Sort(goTypes)
	if !slices.Equal(typst, goTypes) {
		t.Fatalf("registries differ:\n typst: %v\n go:    %v", typst, goTypes)
	}
}

// Every variant and prop the Go registry accepts must be handled by the Typst
// library: its name has to appear there as a string literal.
func TestRegistryVariantsAndPropsInTypst(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("..", "render", "typst", "lib", "components.typ"))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range Registry() {
		for _, v := range c.Variants {
			if !strings.Contains(string(src), `"`+v+`"`) {
				t.Errorf("%s: variant %q is not handled in components.typ", c.Type, v)
			}
		}
		for p := range c.Props {
			if !strings.Contains(string(src), `"`+p+`"`) {
				t.Errorf("%s: prop %q is not read in components.typ", c.Type, p)
			}
		}
	}
}

// Built-in templates must look different, not be recolours of each other:
// no two may share the same layout skeleton (row and cell structure).
func TestBuiltinsHaveDistinctLayouts(t *testing.T) {
	seen := map[string]string{}
	for _, s := range Builtins() {
		var b strings.Builder
		for _, r := range s.Layout.Rows {
			b.WriteString("|")
			for _, c := range r.Cells {
				fmt.Fprintf(&b, "%d+%d:", c.Offset, c.Span)
				for _, id := range c.Components {
					comp := s.Components[id]
					b.WriteString(comp.Type + "/" + comp.Variant + ",")
				}
			}
		}
		if other, ok := seen[b.String()]; ok {
			t.Errorf("%s and %s have the same layout", s.ID, other)
		}
		seen[b.String()] = s.ID
	}
}

// Fonts are downloaded by scripts/fetch-fonts.sh from fonts/fonts.lock, so the
// lock file (not the folder) is what every bundled family must appear in.
func TestBundledFontsAreLocked(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "fonts", "fonts.lock"))
	if err != nil {
		t.Fatal(err)
	}
	var files []string
	for line := range strings.Lines(string(raw)) {
		f := strings.Fields(line)
		if len(f) == 0 || strings.HasPrefix(f[0], "#") {
			continue
		}
		if len(f) != 3 || len(f[0]) != 64 || !strings.HasPrefix(f[2], "https://") {
			t.Errorf("malformed fonts.lock line: %q", strings.TrimSpace(line))
			continue
		}
		files = append(files, strings.ReplaceAll(f[1], "-", ""))
	}
	for _, f := range BundledFonts {
		prefix := strings.ReplaceAll(f, " ", "")
		if !slices.ContainsFunc(files, func(n string) bool { return strings.HasPrefix(n, prefix) && strings.HasSuffix(n, ".ttf") }) {
			t.Errorf("font %q has no file in fonts.lock", f)
		}
		if !slices.Contains(files, prefix+"OFL.txt") {
			t.Errorf("font %q has no licence file in fonts.lock", f)
		}
	}
}

func TestValidateCatchesProblems(t *testing.T) {
	base, _ := Builtin("spec")
	mutate := func(f func(*Spec)) Spec {
		s := base
		s.Components = map[string]Component{}
		for k, v := range base.Components {
			s.Components[k] = v
		}
		s.Layout.Rows = slices.Clone(base.Layout.Rows)
		f(&s)
		return s
	}
	cases := map[string]Spec{
		"unknown font": mutate(func(s *Spec) { s.Theme.Fonts.Body = "Comic Sans MS" }),
		"unknown type": mutate(func(s *Spec) { s.Components["notes"] = Component{Type: "script"} }),
		"bad variant":  mutate(func(s *Spec) { s.Components["totals"] = Component{Type: "totals", Variant: "neon"} }),
		"bad prop": mutate(func(s *Spec) {
			s.Components["totals"] = Component{Type: "totals", Props: map[string]any{"width": 500.0}}
		}),
		"missing reference": mutate(func(s *Spec) {
			s.Layout.Rows = append(s.Layout.Rows, Row{Cells: []Cell{{Components: []string{"ghost"}, Span: 12}}})
		}),
		"placed twice": mutate(func(s *Spec) {
			s.Layout.Rows = append(s.Layout.Rows, Row{Cells: []Cell{{Components: []string{"notes"}, Span: 12}}})
		}),
		"overflowing row": mutate(func(s *Spec) {
			s.Layout.Rows = append(s.Layout.Rows, Row{Cells: []Cell{{Components: []string{"x1"}, Span: 12, Offset: 2}}})
		}),
		"hidden line items": mutate(func(s *Spec) {
			f := false
			c := s.Components["lineItems"]
			c.Visible = &f
			s.Components["lineItems"] = c
		}),
		"unknown client variant": mutate(func(s *Spec) {
			s.Components["client"] = Component{Type: "client", Variant: "billboard"}
		}),
		"hero size out of range": mutate(func(s *Spec) {
			s.Components["client"] = Component{Type: "client", Variant: "hero", Props: map[string]any{"size": 200.0}}
		}),
		"bad panel prop": mutate(func(s *Spec) {
			s.Components["notes"] = Component{Type: "amountDue", Variant: "panel", Props: map[string]any{"showMeta": "yes"}}
		}),
		"band not first row": mutate(func(s *Spec) { s.Layout.Rows[0], s.Layout.Rows[1] = s.Layout.Rows[1], s.Layout.Rows[0] }),
	}
	for name, s := range cases {
		if !HasErrors(Validate(s)) {
			t.Errorf("%s: expected an error", name)
		}
	}
}

func TestResolveVariant(t *testing.T) {
	spec, _ := Builtin("spec")
	if got := Resolve(spec, VariantDark).Theme.Colors.Background; got != spec.Variants.Dark.Colors.Background {
		t.Errorf("dark variant not applied: %s", got)
	}
	margin, _ := Builtin("margin")
	if Resolve(margin, VariantDark).Theme.Colors != margin.Theme.Colors {
		t.Error("design without a dark variant should be unchanged")
	}
}

func TestContrastRatio(t *testing.T) {
	r, _ := ContrastRatio("#000000", "#FFFFFF")
	if r < 20.9 || r > 21.1 {
		t.Errorf("black on white = %.2f, want 21", r)
	}
}

func TestUnreadableThemeIsAWarningButTheAIMustAvoidIt(t *testing.T) {
	s, _ := Builtin("grid")
	s.Theme.Colors.Text = "#F5F5F5"
	if HasErrors(Validate(s)) {
		t.Fatalf("low contrast must not block a person's design: %v", Validate(s))
	}
	warned := false
	for _, is := range Validate(s) {
		warned = warned || (is.Severity == SeverityWarning && strings.Contains(is.Message, "hard to read"))
	}
	if !warned {
		t.Fatalf("low contrast should still be flagged: %v", Validate(s))
	}
	if !HasErrors(Unreadable(s)) {
		t.Fatal("Unreadable should report light text on paper as an error")
	}
}
