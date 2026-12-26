package design

import (
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"sort"
)

//go:embed templates/*.json
var templateFS embed.FS

var builtins = mustLoadBuiltins()

func mustLoadBuiltins() map[string]Spec {
	files, err := fs.Glob(templateFS, "templates/*.json")
	if err != nil {
		panic(err)
	}
	out := map[string]Spec{}
	for _, f := range files {
		raw, err := templateFS.ReadFile(f)
		if err != nil {
			panic(err)
		}
		var s Spec
		if err := json.Unmarshal(raw, &s); err != nil {
			panic(fmt.Sprintf("built-in template %s: %v", f, err))
		}
		out[s.ID] = s
	}
	return out
}

// Builtins returns the built-in templates sorted by name.
func Builtins() []Spec {
	out := make([]Spec, 0, len(builtins))
	for _, s := range builtins {
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Builtin returns a built-in template by id.
func Builtin(id string) (Spec, bool) {
	s, ok := builtins[id]
	return s, ok
}

// Variant names a colour variant of a design.
type Variant string

const (
	VariantDefault Variant = "default"
	VariantDark    Variant = "dark"
)

// HasDark reports whether the design defines a dark variant.
func (s Spec) HasDark() bool { return s.Variants != nil && s.Variants.Dark != nil }

// Resolve returns the spec with the requested colour variant applied. A design
// without that variant is returned unchanged: one design, shown the same in
// both app themes.
func Resolve(s Spec, v Variant) Spec {
	if v == VariantDark && s.HasDark() {
		s.Theme.Colors = s.Variants.Dark.Colors
	}
	return s
}
