package ai

import (
	"fmt"
	"reflect"
	"strings"
)

// Enumer lets a string type list its allowed values in generated schemas
// (for example the bundled fonts, which come from code rather than a tag).
type Enumer interface {
	SchemaEnum() []string
}

// SchemaFor returns a JSON Schema for the Go type of v, in the subset that
// strict structured output and strict tools accept on both adapters:
//
//   - every property is required and objects have additionalProperties: false
//     (express "not set" with an empty string, 0 or an empty list, and say so
//     in the doc tag);
//   - no numeric or length constraints (they are checked in Go afterwards);
//   - maps are not allowed: use a list of key/value objects instead.
//
// Struct tags: json (name, "-" to skip), doc (description), enum
// (comma-separated values) and pattern (a simple regular expression).
func SchemaFor(v any) map[string]any {
	return schemaOf(reflect.TypeOf(v), "")
}

var enumerType = reflect.TypeFor[Enumer]()

func schemaOf(t reflect.Type, path string) map[string]any {
	if t.Kind() == reflect.Pointer {
		inner := schemaOf(t.Elem(), path)
		if typ, ok := inner["type"].(string); ok && inner["enum"] == nil {
			inner["type"] = []string{typ, "null"}
			return inner
		}
		return map[string]any{"anyOf": []any{inner, map[string]any{"type": "null"}}}
	}
	if t.Implements(enumerType) {
		e := reflect.Zero(t).Interface().(Enumer)
		return map[string]any{"type": "string", "enum": e.SchemaEnum()}
	}
	switch t.Kind() {
	case reflect.String:
		return map[string]any{"type": "string"}
	case reflect.Bool:
		return map[string]any{"type": "boolean"}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return map[string]any{"type": "integer"}
	case reflect.Float32, reflect.Float64:
		return map[string]any{"type": "number"}
	case reflect.Slice, reflect.Array:
		return map[string]any{"type": "array", "items": schemaOf(t.Elem(), path+"[]")}
	case reflect.Struct:
		props := map[string]any{}
		required := []string{}
		for i := range t.NumField() {
			f := t.Field(i)
			if !f.IsExported() {
				continue
			}
			name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
			if name == "-" {
				continue
			}
			if name == "" {
				name = f.Name
			}
			s := schemaOf(f.Type, path+"."+name)
			if d := f.Tag.Get("doc"); d != "" {
				s["description"] = d
			}
			if e := f.Tag.Get("enum"); e != "" {
				s["enum"] = strings.Split(e, ",")
			}
			if p := f.Tag.Get("pattern"); p != "" {
				s["pattern"] = p
			}
			props[name] = s
			required = append(required, name)
		}
		return map[string]any{"type": "object", "properties": props, "required": required, "additionalProperties": false}
	}
	panic(fmt.Sprintf("ai.SchemaFor: %s at %q is not supported in structured output schemas", t, path))
}
