package design

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func TestBuiltinsAreValid(t *testing.T) {
	if len(Builtins()) < 3 {
		t.Fatalf("expected at least 3 built-in templates, got %d", len(Builtins()))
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
		"unreadable text":    mutate(func(s *Spec) { s.Theme.Colors.Text = "#F5F5F5" }),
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
