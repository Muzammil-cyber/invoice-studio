package design

// PropKind describes how a component prop is validated.
type PropKind struct {
	Kind     string   `json:"kind" enum:"number,bool,enum"`
	Min      float64  `json:"min,omitempty"`
	Max      float64  `json:"max,omitempty"`
	Values   []string `json:"values,omitempty"`
	Default  any      `json:"default,omitempty"`
	Describe string   `json:"description"`
}

// ComponentType is a registry entry. The Typst library implements the same
// types (render/typst/lib/components.typ); a test keeps the two in sync.
type ComponentType struct {
	Type        string              `json:"type"`
	Description string              `json:"description"`
	Variants    []string            `json:"variants"`
	Props       map[string]PropKind `json:"props,omitempty"`
	// Flowing components may break across pages.
	Flowing bool `json:"flowing"`
	// Wide components get a warning when placed in less than half the grid.
	Wide bool `json:"wide"`
	// Required components must exist and be visible in every design.
	Required bool `json:"required"`
}

var colorTokens = []string{"background", "text", "muted", "accent", "onAccent", "rule", "surface"}

var registry = []ComponentType{
	{Type: "title", Description: "The document title and number", Variants: []string{"plain", "display"}, Props: map[string]PropKind{
		"align": {Kind: "enum", Values: []string{"left", "right"}, Default: "left", Describe: "Alignment within its cell"},
	}},
	{Type: "brand", Description: "Logo and business name, or the name alone as a wordmark", Variants: []string{}, Props: map[string]PropKind{
		"useLogo":    {Kind: "bool", Default: true, Describe: "Show logo"},
		"logoHeight": {Kind: "number", Min: 4, Max: 40, Default: 14, Describe: "Logo height in millimetres"},
		"showName":   {Kind: "bool", Default: true, Describe: "Business name beside the logo"},
	}},
	{Type: "masthead", Description: "Brand and title in one row; the band variant bleeds to the page edges", Variants: []string{"split", "band"}, Props: map[string]PropKind{
		"useLogo":    {Kind: "bool", Default: true, Describe: "Show logo"},
		"logoHeight": {Kind: "number", Min: 4, Max: 40, Default: 14, Describe: "Logo height in millimetres"},
		"showName":   {Kind: "bool", Default: true, Describe: "Business name beside the logo"},
		"logoTile":   {Kind: "bool", Default: true, Describe: "Logo on a paper-coloured tile"},
	}},
	{Type: "business", Description: "Who the invoice is from", Variants: []string{}, Props: map[string]PropKind{
		"showLabel": {Kind: "bool", Default: true, Describe: "Show the 'From' label"},
	}},
	{Type: "client", Description: "Who the invoice is billed to; the hero variant sets the client's name as a large headline", Variants: []string{"plain", "hero"}, Props: map[string]PropKind{
		"showLabel": {Kind: "bool", Default: true, Describe: "Show the 'Billed to' label"},
		"size":      {Kind: "number", Min: 18, Max: 72, Default: 40, Describe: "Headline size in points (hero variant)"},
		"color":     {Kind: "enum", Values: colorTokens, Default: "text", Describe: "Headline colour token (hero variant)"},
	}},
	{Type: "meta", Description: "Dates, terms and references", Variants: []string{"stack", "inline", "cells", "columns", "ledger"}, Props: map[string]PropKind{
		"columns": {Kind: "number", Min: 1, Max: 6, Default: 4, Describe: "Items per row (cells and columns variants)"},
	}},
	{Type: "amountDue", Description: "The amount due, emphasised; the panel variant is a solid accent block", Variants: []string{"display", "compact", "panel"}, Props: map[string]PropKind{
		"showMeta":  {Kind: "bool", Default: false, Describe: "List dates and terms inside the panel (panel variant)"},
		"minHeight": {Kind: "number", Min: 0, Max: 200, Default: 0, Describe: "Minimum panel height in millimetres (panel variant)"},
		"bleed":     {Kind: "bool", Default: true, Describe: "Run the panel to the page edge when it touches the top or right margin (panel variant)"},
	}},
	{Type: "lineItems", Description: "The table of work and products", Variants: []string{"minimal", "ruled", "striped", "ledger"}, Flowing: true, Wide: true, Required: true, Props: map[string]PropKind{
		"showQuantity": {Kind: "bool", Default: true, Describe: "Show quantity and rate columns"},
		"numbered":     {Kind: "bool", Default: false, Describe: "Number the lines"},
	}},
	{Type: "totals", Description: "Subtotal, discounts, taxes and total", Variants: []string{"stack", "boxed", "band", "ledger"}, Required: true, Props: map[string]PropKind{
		"width": {Kind: "number", Min: 30, Max: 100, Default: 55, Describe: "Width as a percentage of its cell"},
	}},
	{Type: "payment", Description: "How to pay", Variants: []string{"table", "stack"}},
	{Type: "notes", Description: "Notes to the client", Variants: []string{}, Flowing: true},
	{Type: "divider", Description: "A horizontal rule", Variants: []string{}, Props: map[string]PropKind{
		"weight": {Kind: "number", Min: 0.5, Max: 8, Default: 1, Describe: "Multiple of the theme's rule weight"},
		"color":  {Kind: "enum", Values: colorTokens, Default: "rule", Describe: "Colour token"},
		"double": {Kind: "bool", Default: false, Describe: "Draw two parallel rules"},
	}},
	{Type: "spacer", Description: "Vertical space", Variants: []string{}, Props: map[string]PropKind{
		"height": {Kind: "number", Min: 1, Max: 60, Default: 6, Describe: "Height in millimetres"},
	}},
}

var registryByType = func() map[string]ComponentType {
	m := make(map[string]ComponentType, len(registry))
	for _, c := range registry {
		m[c.Type] = c
	}
	return m
}()

// Registry returns all component types.
func Registry() []ComponentType { return registry }

// BundledFonts are the font families shipped in /fonts (all SIL OFL).
var BundledFonts = []string{
	"Bricolage Grotesque",
	"Crimson Pro",
	"Geist Mono",
	"IBM Plex Serif",
	"Instrument Sans",
	"Instrument Serif",
	"JetBrains Mono",
	"Libre Baskerville",
	"Lora",
	"Outfit",
	"Work Sans",
	"Young Serif",
}
