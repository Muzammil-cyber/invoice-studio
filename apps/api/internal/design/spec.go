// Package design defines the DesignSpec: the versioned, structured description
// of an invoice design. Templates, the visual editor and AI all produce specs;
// the renderer consumes them. Specs are data only and never contain code.
package design

// CurrentSpecVersion is the only spec version this build reads.
const CurrentSpecVersion = 1

type Spec struct {
	SpecVersion int    `json:"specVersion" enum:"1" doc:"Spec format version"`
	ID          string `json:"id,omitempty" maxLength:"64" pattern:"^[a-z0-9-]+$"`
	Name        string `json:"name" minLength:"1" maxLength:"80"`
	Description string `json:"description,omitempty" maxLength:"300"`

	Page        Page                 `json:"page"`
	Theme       Theme                `json:"theme"`
	Variants    *Variants            `json:"variants,omitempty" doc:"Optional extra colour variants. Without a dark variant the design looks the same in both app themes."`
	Layout      Layout               `json:"layout"`
	Components  map[string]Component `json:"components" doc:"Components by id; ids are referenced from layout cells"`
	Decorations []Decoration         `json:"decorations,omitempty" maxItems:"40" doc:"Background shapes drawn behind content"`
}

type Page struct {
	Size    string  `json:"size" enum:"a4,letter"`
	Margins Margins `json:"margins" doc:"Millimetres"`
	Footer  *Footer `json:"footer,omitempty"`
}

type Margins struct {
	Top    float64 `json:"top" minimum:"5" maximum:"60"`
	Right  float64 `json:"right" minimum:"5" maximum:"60"`
	Bottom float64 `json:"bottom" minimum:"5" maximum:"60"`
	Left   float64 `json:"left" minimum:"5" maximum:"60"`
}

type Footer struct {
	PageNumbers bool `json:"pageNumbers" doc:"Show 'Page n of total' when there is more than one page"`
}

type Theme struct {
	Fonts      Fonts     `json:"fonts"`
	Colors     Colors    `json:"colors"`
	Type       TypeScale `json:"type"`
	RuleWeight float64   `json:"ruleWeight" minimum:"0.25" maximum:"3" doc:"Base rule thickness in points"`
}

type Fonts struct {
	Heading string `json:"heading" doc:"A bundled font family"`
	Body    string `json:"body" doc:"A bundled font family"`
	Mono    string `json:"mono" doc:"A bundled font family"`
	Numbers string `json:"numbers,omitempty" enum:"body,mono" doc:"Font used for amounts and figures"`
}

const hexColor = "^#[0-9A-Fa-f]{6}$"

type Colors struct {
	Background string `json:"background" pattern:"^#[0-9A-Fa-f]{6}$"`
	Text       string `json:"text" pattern:"^#[0-9A-Fa-f]{6}$"`
	Muted      string `json:"muted" pattern:"^#[0-9A-Fa-f]{6}$"`
	Accent     string `json:"accent" pattern:"^#[0-9A-Fa-f]{6}$"`
	OnAccent   string `json:"onAccent" pattern:"^#[0-9A-Fa-f]{6}$" doc:"Text drawn on the accent colour"`
	Rule       string `json:"rule" pattern:"^#[0-9A-Fa-f]{6}$"`
	Surface    string `json:"surface" pattern:"^#[0-9A-Fa-f]{6}$" doc:"Tinted backgrounds such as boxes and stripes"`
}

type TypeScale struct {
	Base          float64  `json:"base" minimum:"7" maximum:"14" doc:"Body size in points"`
	Scale         float64  `json:"scale" minimum:"1.05" maximum:"1.6" doc:"Ratio between heading sizes"`
	HeadingWeight string   `json:"headingWeight,omitempty" enum:"regular,bold"`
	Display       *float64 `json:"display,omitempty" minimum:"20" maximum:"120" doc:"Display heading size in points"`
	Leading       *float64 `json:"leading,omitempty" minimum:"0.3" maximum:"1.2" doc:"Line spacing in em"`
}

type Variants struct {
	Dark *ColorVariant `json:"dark,omitempty"`
}

type ColorVariant struct {
	Colors Colors `json:"colors"`
}

type Layout struct {
	Columns int     `json:"columns" minimum:"1" maximum:"12"`
	Gutter  float64 `json:"gutter" minimum:"0" maximum:"20" doc:"Millimetres between columns"`
	Rows    []Row   `json:"rows" minItems:"1" maxItems:"30"`
}

type Row struct {
	Gap   *float64 `json:"gap,omitempty" minimum:"0" maximum:"60" doc:"Millimetres above this row"`
	Cells []Cell   `json:"cells" minItems:"1" maxItems:"12"`
}

type Cell struct {
	Components []string `json:"components" minItems:"1" maxItems:"12" doc:"Component ids stacked top to bottom"`
	Span       int      `json:"span" minimum:"1" maximum:"12"`
	Offset     int      `json:"offset,omitempty" minimum:"0" maximum:"11" doc:"Empty columns before this cell"`
	Gap        *float64 `json:"gap,omitempty" minimum:"0" maximum:"40" doc:"Millimetres between stacked components"`
	Align      string   `json:"align,omitempty" enum:"top,bottom"`
}

type Component struct {
	Type    string          `json:"type" doc:"Component type from the registry"`
	Variant string          `json:"variant,omitempty"`
	Visible *bool           `json:"visible,omitempty"`
	Props   map[string]any  `json:"props,omitempty"`
	Style   *ComponentStyle `json:"style,omitempty" doc:"Optional overrides of the theme for this component"`
}

// ComponentStyle overrides the theme for one component. Colours are theme
// token names, so a dark variant still applies.
type ComponentStyle struct {
	Color     string   `json:"color,omitempty" enum:"text,muted,accent,onAccent,background" doc:"Text colour token"`
	Fill      string   `json:"fill,omitempty" enum:"background,text,muted,accent,onAccent,rule,surface" doc:"Background colour token behind the component"`
	Padding   *float64 `json:"padding,omitempty" minimum:"0" maximum:"20" doc:"Millimetres between the background's edge and the content"`
	Align     string   `json:"align,omitempty" enum:"left,center,right" doc:"Text alignment within the cell"`
	TextScale *float64 `json:"textScale,omitempty" minimum:"0.7" maximum:"1.6" doc:"Multiplies the theme's text sizes for this component"`
}

// IsVisible reports whether the component is shown (default true).
func (c Component) IsVisible() bool { return c.Visible == nil || *c.Visible }

type Decoration struct {
	Type      string   `json:"type" enum:"rect,circle,line"`
	X         float64  `json:"x" minimum:"-50" maximum:"300" doc:"Millimetres from the page's left edge"`
	Y         float64  `json:"y" minimum:"-50" maximum:"350" doc:"Millimetres from the page's top edge"`
	W         float64  `json:"w,omitempty" minimum:"0" maximum:"400"`
	H         float64  `json:"h,omitempty" minimum:"0" maximum:"400"`
	Fill      string   `json:"fill,omitempty" doc:"Colour token name or #RRGGBB"`
	Stroke    string   `json:"stroke,omitempty" doc:"Colour token name or #RRGGBB"`
	Thickness float64  `json:"thickness,omitempty" minimum:"0" maximum:"20"`
	Angle     float64  `json:"angle,omitempty" minimum:"-360" maximum:"360"`
	Opacity   *float64 `json:"opacity,omitempty" minimum:"0" maximum:"1"`
	Pages     string   `json:"pages,omitempty" enum:"all,first"`
}
