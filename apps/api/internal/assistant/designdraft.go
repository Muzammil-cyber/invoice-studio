package assistant

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"invoice-studio/api/internal/design"
)

// The model doesn't write a design.Spec directly: strict structured output
// can't express maps (components by id, free-form props), optional fields or
// numeric ranges. It writes a DesignDraft, which has the same content in that
// subset (lists instead of maps, every field present, sentinels instead of
// absent values). DraftToSpec turns it into a Spec, which is then checked
// with the API's own JSON schema and design.Validate. SpecToDraft goes the
// other way, so a current design can be sent to the model to change.
//
// The designspec-authoring skill documents this format; keep them in step.

// DesignDraft is the model's output for design generation and changes.
type DesignDraft struct {
	Rationale   string            `json:"rationale" doc:"One or two plain sentences for the owner: the direction you chose and why. No marketing language."`
	Name        string            `json:"name" doc:"Short design name, at most 80 characters"`
	Description string            `json:"description" doc:"One sentence describing the look, at most 300 characters"`
	Page        DraftPage         `json:"page"`
	Theme       DraftTheme        `json:"theme"`
	Dark        DraftDark         `json:"dark"`
	Layout      DraftLayout       `json:"layout"`
	Components  []DraftComponent  `json:"components" doc:"Every component, each placed exactly once in layout"`
	Decorations []DraftDecoration `json:"decorations" doc:"Background shapes behind the content; usually empty. At most 40."`
}

type DraftPage struct {
	Size        string       `json:"size" enum:"a4,letter"`
	Margins     DraftMargins `json:"margins" doc:"Millimetres, each 5 to 60"`
	PageNumbers bool         `json:"pageNumbers" doc:"Show 'Page n of total' on multi-page invoices"`
}

type DraftMargins struct {
	Top    float64 `json:"top"`
	Right  float64 `json:"right"`
	Bottom float64 `json:"bottom"`
	Left   float64 `json:"left"`
}

type DraftTheme struct {
	Fonts      DraftFonts  `json:"fonts"`
	Colors     DraftColors `json:"colors"`
	Type       DraftType   `json:"type"`
	RuleWeight float64     `json:"ruleWeight" doc:"Base rule thickness in points, 0.25 to 3"`
}

type DraftFonts struct {
	Heading FontName `json:"heading"`
	Body    FontName `json:"body"`
	Mono    FontName `json:"mono"`
	Numbers string   `json:"numbers" enum:"body,mono" doc:"Font used for amounts and figures"`
}

type DraftColors struct {
	Background string `json:"background" pattern:"^#[0-9A-Fa-f]{6}$"`
	Text       string `json:"text" pattern:"^#[0-9A-Fa-f]{6}$"`
	Muted      string `json:"muted" pattern:"^#[0-9A-Fa-f]{6}$"`
	Accent     string `json:"accent" pattern:"^#[0-9A-Fa-f]{6}$"`
	OnAccent   string `json:"onAccent" pattern:"^#[0-9A-Fa-f]{6}$" doc:"Text drawn on the accent colour"`
	Rule       string `json:"rule" pattern:"^#[0-9A-Fa-f]{6}$"`
	Surface    string `json:"surface" pattern:"^#[0-9A-Fa-f]{6}$" doc:"Tinted backgrounds such as boxes and stripes"`
}

type DraftType struct {
	Base          float64 `json:"base" doc:"Body size in points, 7 to 14"`
	Scale         float64 `json:"scale" doc:"Ratio between heading sizes, 1.05 to 1.6"`
	HeadingWeight string  `json:"headingWeight" enum:"regular,bold"`
	Display       float64 `json:"display" doc:"Display heading size in points, 20 to 120, or 0 for automatic"`
	Leading       float64 `json:"leading" doc:"Line spacing in em, 0.3 to 1.2, or 0 for the default"`
}

type DraftDark struct {
	Enabled bool        `json:"enabled" doc:"Whether the design has a dark variant; when false the colours below are ignored"`
	Colors  DraftColors `json:"colors"`
}

type DraftLayout struct {
	Columns int        `json:"columns" doc:"Grid columns, 1 to 12"`
	Gutter  float64    `json:"gutter" doc:"Millimetres between columns, 0 to 20"`
	Rows    []DraftRow `json:"rows" doc:"1 to 30 rows, top to bottom"`
}

type DraftRow struct {
	Gap   float64     `json:"gap" doc:"Millimetres above this row, 0 to 60, or -1 for the default"`
	Cells []DraftCell `json:"cells"`
}

type DraftCell struct {
	Components []string `json:"components" doc:"Component ids stacked top to bottom"`
	Span       int      `json:"span" doc:"Columns this cell spans"`
	Offset     int      `json:"offset" doc:"Empty columns before this cell, usually 0"`
	Gap        float64  `json:"gap" doc:"Millimetres between stacked components, 0 to 40, or -1 for the default"`
	Align      string   `json:"align" enum:"top,bottom" doc:"Vertical alignment within the row"`
}

type DraftComponent struct {
	ID      string        `json:"id" pattern:"^[A-Za-z][A-Za-z0-9_-]*$" doc:"Unique id, e.g. lineItems or ruleTop"`
	Type    ComponentType `json:"type"`
	Variant string        `json:"variant" doc:"One of the type's variants, or empty for its default"`
	Visible bool          `json:"visible"`
	Props   []DraftProp   `json:"props" doc:"Only props the type defines; omit the rest to use defaults"`
}

type DraftProp struct {
	Key   string `json:"key"`
	Value string `json:"value" doc:"The value as text: a number like 14, true or false, or an enum value"`
}

type DraftDecoration struct {
	Type      string  `json:"type" enum:"rect,circle,line"`
	X         float64 `json:"x" doc:"Millimetres from the page's left edge"`
	Y         float64 `json:"y" doc:"Millimetres from the page's top edge"`
	W         float64 `json:"w"`
	H         float64 `json:"h"`
	Fill      string  `json:"fill" doc:"Colour token name or #RRGGBB, or empty for none"`
	Stroke    string  `json:"stroke" doc:"Colour token name or #RRGGBB, or empty for none"`
	Thickness float64 `json:"thickness"`
	Angle     float64 `json:"angle"`
	Opacity   float64 `json:"opacity" doc:"0 to 1"`
	Pages     string  `json:"pages" enum:"all,first"`
}

// FontName is one of the bundled fonts.
type FontName string

func (FontName) SchemaEnum() []string { return design.BundledFonts }

// ComponentType is one of the registry's component types.
type ComponentType string

func (ComponentType) SchemaEnum() []string {
	out := []string{}
	for _, c := range design.Registry() {
		out = append(out, c.Type)
	}
	return out
}

func optional(v float64, unset float64) *float64 {
	if v == unset {
		return nil
	}
	return &v
}

func colors(c DraftColors) design.Colors {
	return design.Colors{
		Background: strings.ToUpper(c.Background), Text: strings.ToUpper(c.Text), Muted: strings.ToUpper(c.Muted),
		Accent: strings.ToUpper(c.Accent), OnAccent: strings.ToUpper(c.OnAccent), Rule: strings.ToUpper(c.Rule),
		Surface: strings.ToUpper(c.Surface),
	}
}

func draftColors(c design.Colors) DraftColors {
	return DraftColors{c.Background, c.Text, c.Muted, c.Accent, c.OnAccent, c.Rule, c.Surface}
}

// DraftToSpec converts the model's draft into a DesignSpec. It does not
// validate; see CheckSpec.
func DraftToSpec(d DesignDraft) design.Spec {
	s := design.Spec{
		SpecVersion: design.CurrentSpecVersion,
		Name:        strings.TrimSpace(d.Name),
		Description: strings.TrimSpace(d.Description),
		Page: design.Page{
			Size:    strings.ToLower(d.Page.Size),
			Margins: design.Margins{Top: d.Page.Margins.Top, Right: d.Page.Margins.Right, Bottom: d.Page.Margins.Bottom, Left: d.Page.Margins.Left},
		},
		Theme: design.Theme{
			Fonts:  design.Fonts{Heading: string(d.Theme.Fonts.Heading), Body: string(d.Theme.Fonts.Body), Mono: string(d.Theme.Fonts.Mono), Numbers: strings.ToLower(d.Theme.Fonts.Numbers)},
			Colors: colors(d.Theme.Colors),
			Type: design.TypeScale{
				Base: d.Theme.Type.Base, Scale: d.Theme.Type.Scale, HeadingWeight: strings.ToLower(d.Theme.Type.HeadingWeight),
				Display: optional(d.Theme.Type.Display, 0), Leading: optional(d.Theme.Type.Leading, 0),
			},
			RuleWeight: d.Theme.RuleWeight,
		},
		Layout:     design.Layout{Columns: d.Layout.Columns, Gutter: d.Layout.Gutter},
		Components: map[string]design.Component{},
	}
	if s.Name == "" {
		s.Name = "AI design"
	}
	if d.Page.PageNumbers {
		s.Page.Footer = &design.Footer{PageNumbers: true}
	}
	if d.Dark.Enabled {
		s.Variants = &design.Variants{Dark: &design.ColorVariant{Colors: colors(d.Dark.Colors)}}
	}
	for _, r := range d.Layout.Rows {
		row := design.Row{Gap: nonNegative(r.Gap)}
		for _, c := range r.Cells {
			cell := design.Cell{Components: c.Components, Span: c.Span, Offset: c.Offset, Gap: nonNegative(c.Gap)}
			if strings.EqualFold(c.Align, "bottom") {
				cell.Align = "bottom"
			}
			row.Cells = append(row.Cells, cell)
		}
		s.Layout.Rows = append(s.Layout.Rows, row)
	}
	reg := map[string]design.ComponentType{}
	for _, ct := range design.Registry() {
		reg[ct.Type] = ct
	}
	for _, c := range d.Components {
		comp := design.Component{Type: string(c.Type), Variant: c.Variant}
		if !c.Visible {
			f := false
			comp.Visible = &f
		}
		for _, p := range c.Props {
			if comp.Props == nil {
				comp.Props = map[string]any{}
			}
			comp.Props[p.Key] = propValue(reg[comp.Type].Props[p.Key], p.Value)
		}
		// A duplicate id keeps the first; CheckSpec reports it.
		if _, dup := s.Components[c.ID]; !dup {
			s.Components[c.ID] = comp
		}
	}
	for _, dec := range d.Decorations {
		op := dec.Opacity
		s.Decorations = append(s.Decorations, design.Decoration{
			Type: dec.Type, X: dec.X, Y: dec.Y, W: dec.W, H: dec.H, Fill: dec.Fill, Stroke: dec.Stroke,
			Thickness: dec.Thickness, Angle: dec.Angle, Opacity: &op, Pages: dec.Pages,
		})
	}
	return s
}

func nonNegative(v float64) *float64 {
	if v < 0 {
		return nil
	}
	return &v
}

// propValue reads a prop's text value using the registry's kind for it.
// Values that don't parse stay text so validation reports them.
func propValue(pk design.PropKind, v string) any {
	v = strings.TrimSpace(v)
	switch pk.Kind {
	case "number":
		if f, err := strconv.ParseFloat(v, 64); err == nil {
			return f
		}
	case "bool":
		if b, err := strconv.ParseBool(v); err == nil {
			return b
		}
	}
	return v
}

// SpecToDraft converts a DesignSpec to the draft format, so a current design
// can be sent to the model.
func SpecToDraft(s design.Spec) DesignDraft {
	d := DesignDraft{
		Name: s.Name, Description: s.Description,
		Page: DraftPage{
			Size:        s.Page.Size,
			Margins:     DraftMargins{s.Page.Margins.Top, s.Page.Margins.Right, s.Page.Margins.Bottom, s.Page.Margins.Left},
			PageNumbers: s.Page.Footer != nil && s.Page.Footer.PageNumbers,
		},
		Theme: DraftTheme{
			Fonts:      DraftFonts{FontName(s.Theme.Fonts.Heading), FontName(s.Theme.Fonts.Body), FontName(s.Theme.Fonts.Mono), s.Theme.Fonts.Numbers},
			Colors:     draftColors(s.Theme.Colors),
			Type:       DraftType{Base: s.Theme.Type.Base, Scale: s.Theme.Type.Scale, HeadingWeight: s.Theme.Type.HeadingWeight},
			RuleWeight: s.Theme.RuleWeight,
		},
		Layout:      DraftLayout{Columns: s.Layout.Columns, Gutter: s.Layout.Gutter, Rows: []DraftRow{}},
		Components:  []DraftComponent{},
		Decorations: []DraftDecoration{},
	}
	if d.Theme.Fonts.Numbers == "" {
		d.Theme.Fonts.Numbers = "body"
	}
	if d.Theme.Type.HeadingWeight == "" {
		d.Theme.Type.HeadingWeight = "bold"
	}
	if s.Theme.Type.Display != nil {
		d.Theme.Type.Display = *s.Theme.Type.Display
	}
	if s.Theme.Type.Leading != nil {
		d.Theme.Type.Leading = *s.Theme.Type.Leading
	}
	if s.HasDark() {
		d.Dark = DraftDark{Enabled: true, Colors: draftColors(s.Variants.Dark.Colors)}
	} else {
		d.Dark = DraftDark{Colors: draftColors(s.Theme.Colors)}
	}
	gap := func(p *float64) float64 {
		if p == nil {
			return -1
		}
		return *p
	}
	var order []string
	for _, r := range s.Layout.Rows {
		row := DraftRow{Gap: gap(r.Gap), Cells: []DraftCell{}}
		for _, c := range r.Cells {
			align := c.Align
			if align == "" {
				align = "top"
			}
			row.Cells = append(row.Cells, DraftCell{Components: c.Components, Span: c.Span, Offset: c.Offset, Gap: gap(c.Gap), Align: align})
			order = append(order, c.Components...)
		}
		d.Layout.Rows = append(d.Layout.Rows, row)
	}
	// Components in layout order, then any that aren't placed.
	ids := slices.Clone(order)
	var rest []string
	for id := range s.Components {
		if !slices.Contains(ids, id) {
			rest = append(rest, id)
		}
	}
	slices.Sort(rest)
	ids = append(ids, rest...)
	seen := map[string]bool{}
	for _, id := range ids {
		c, ok := s.Components[id]
		if !ok || seen[id] {
			continue
		}
		seen[id] = true
		dc := DraftComponent{ID: id, Type: ComponentType(c.Type), Variant: c.Variant, Visible: c.IsVisible(), Props: []DraftProp{}}
		keys := make([]string, 0, len(c.Props))
		for k := range c.Props {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			dc.Props = append(dc.Props, DraftProp{Key: k, Value: propText(c.Props[k])})
		}
		d.Components = append(d.Components, dc)
	}
	for _, dec := range s.Decorations {
		op := 1.0
		if dec.Opacity != nil {
			op = *dec.Opacity
		}
		pages := dec.Pages
		if pages == "" {
			pages = "all"
		}
		d.Decorations = append(d.Decorations, DraftDecoration{dec.Type, dec.X, dec.Y, dec.W, dec.H, dec.Fill, dec.Stroke, dec.Thickness, dec.Angle, op, pages})
	}
	return d
}

func propText(v any) string {
	switch x := v.(type) {
	case bool:
		return strconv.FormatBool(x)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case string:
		return x
	default:
		raw, _ := json.Marshal(x)
		return string(raw)
	}
}

// specSchema is the API's own JSON schema for a DesignSpec (field types,
// ranges, enums, patterns), used to check AI output exactly as a saved or
// previewed design is checked.
var specRegistry = huma.NewMapRegistry("#/components/schemas/", huma.DefaultSchemaNamer)
var specSchema = specRegistry.Schema(reflect.TypeFor[design.Spec](), true, "")

// CheckSpec runs the schema checks and design.Validate on a spec. It returns
// every issue (errors and warnings), with error paths in spec notation.
func CheckSpec(s design.Spec) []design.Issue {
	var issues []design.Issue
	raw, err := json.Marshal(s)
	if err != nil {
		return []design.Issue{{Severity: design.SeverityError, Path: "", Message: err.Error()}}
	}
	var v any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&v); err != nil {
		return []design.Issue{{Severity: design.SeverityError, Path: "", Message: err.Error()}}
	}
	v = numbersToFloat(v)
	res := &huma.ValidateResult{}
	huma.Validate(specRegistry, specSchema, huma.NewPathBuffer([]byte(""), 0), huma.ModeWriteToServer, v, res)
	for _, e := range res.Errors {
		var de *huma.ErrorDetail
		if ed, ok := e.(*huma.ErrorDetail); ok {
			de = ed
		}
		if de != nil {
			issues = append(issues, design.Issue{Severity: design.SeverityError, Path: de.Location, Message: de.Message})
		} else {
			issues = append(issues, design.Issue{Severity: design.SeverityError, Message: e.Error()})
		}
	}
	// The AI is held to readable colours; people may keep low contrast.
	return append(append(issues, design.Validate(s)...), design.Unreadable(s)...)
}

func numbersToFloat(v any) any {
	switch x := v.(type) {
	case json.Number:
		f, _ := x.Float64()
		return f
	case map[string]any:
		for k, e := range x {
			x[k] = numbersToFloat(e)
		}
		return x
	case []any:
		for i, e := range x {
			x[i] = numbersToFloat(e)
		}
		return x
	}
	return v
}

// issueList formats issues for the model's retry message.
func issueList(issues []design.Issue) string {
	var b strings.Builder
	for _, is := range issues {
		if is.Severity != design.SeverityError {
			continue
		}
		path := is.Path
		if path == "" {
			path = "(design)"
		}
		fmt.Fprintf(&b, "- %s: %s\n", path, is.Message)
	}
	return b.String()
}
