package business

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"strings"
	"testing"

	"github.com/google/uuid"

	"invoice-studio/api/internal/db/dbq"
)

func TestFormatNumber(t *testing.T) {
	cases := []struct {
		format, prefix string
		year           int
		seq            int64
		want           string
	}{
		{DefaultNumberFormat, "INV", 2027, 1, "INV-2027-001"},
		{DefaultNumberFormat, "INV", 2027, 42, "INV-2027-042"},
		{DefaultNumberFormat, "INV", 2027, 1234, "INV-2027-1234"}, // never cut
		{"{seq}", "", 2027, 7, "7"},
		{"{seq:1}", "", 2027, 7, "7"},
		{"{seq:9}", "", 2027, 7, "000000007"},
		{"{prefix}{seq:4}", "A", 2027, 12, "A0012"},
		{"{year}/{seq:2}", "INV", 2028, 3, "2028/03"},
		{"INV #{seq}", "X", 2027, 5, "INV #5"},
		{"{prefix}-{seq:3}", "", 2027, 9, "-009"},
		{"{nope}-{seq}", "P", 2027, 1, "{nope}-1"}, // unknown tokens are left alone
		{"{seq:0}", "P", 2027, 1, "{seq:0}"},
	}
	for _, c := range cases {
		if got := FormatNumber(c.format, c.prefix, c.year, c.seq); got != c.want {
			t.Errorf("FormatNumber(%q, %q, %d, %d) = %q, want %q", c.format, c.prefix, c.year, c.seq, got, c.want)
		}
	}
}

func TestValidateNumberFormat(t *testing.T) {
	valid := []string{DefaultNumberFormat, "{seq}", "{seq:1}", "{seq:9}", "INV-{seq:4}", "{year}{seq:3}", "{prefix}/{year}/{seq}"}
	for _, f := range valid {
		if err := ValidateNumberFormat(f); err != nil {
			t.Errorf("%q: unexpected error %v", f, err)
		}
	}
	invalid := map[string]string{
		"":                    "enter a number format",
		"   ":                 "enter a number format",
		"{prefix}-{year}":     "must contain {seq}",
		"INV-001":             "must contain {seq}",
		"{seq:0}":             "{seq:0} is not valid",
		"{seq:10}":            "{seq:10} is not valid",
		"{seq:03}":            "{seq:03} is not valid",
		"{seq:x}":             "{seq:x} is not valid",
		"{month}-{seq}":       "{month} is not a known token",
		"{seq}-{seq:3}":       "only once",
		"{seq}}":              "braces",
		"{{seq}":              "braces",
		"{prefix-{seq}":       "braces",
		"{Prefix}-{seq}":      "{Prefix} is not a known token",
		"{ seq }":             "{ seq } is not a known token",
		"{prefix}-{year}-{}":  "{} is not a known token",
		"{prefix}-{year}-{s}": "{s} is not a known token",
	}
	for f, want := range invalid {
		err := ValidateNumberFormat(f)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: got %v, want error containing %q", f, err, want)
		}
	}
}

func TestPeriod(t *testing.T) {
	if got := Period(DefaultNumberFormat, 2027); got != "2027" {
		t.Errorf("got %q", got)
	}
	if got := Period("{prefix}-{seq:4}", 2027); got != "" {
		t.Errorf("got %q", got)
	}
}

func validInput() BusinessProfileInput {
	return BusinessProfileInput{
		Name: "Northwind Studio", DefaultCurrency: "usd", DefaultPaymentTerms: 14, DefaultTemplateID: "grid",
		InvoicePrefix: "INV", InvoiceNumberFormat: DefaultNumberFormat, Country: "de", Email: "a@b.co",
		PaymentDetails: []PaymentLine{{Label: " Bank ", Value: " Example Bank "}},
	}
}

func fields(errs []FieldError) []string {
	var out []string
	for _, e := range errs {
		out = append(out, e.Field)
	}
	return out
}

func TestValidate(t *testing.T) {
	in := validInput()
	Normalize(&in)
	if errs := Validate(in); len(errs) != 0 {
		t.Fatalf("valid input: %v", errs)
	}
	if in.Country != "DE" || in.DefaultCurrency != "USD" || in.PaymentDetails[0].Label != "Bank" {
		t.Fatalf("not normalized: %+v", in)
	}

	in.Name = "  "
	in.Email = "not-an-email"
	in.Country = "ZZ"
	in.DefaultCurrency = "XXX"
	in.DefaultPaymentTerms = 366
	in.DefaultTemplateID = "nope"
	in.PaymentDetails = []PaymentLine{{Label: "", Value: "x"}, {Label: "y", Value: " "}}
	in.InvoicePrefix = "IN{V"
	in.InvoiceNumberFormat = "{year}"
	Normalize(&in)
	got := strings.Join(fields(Validate(in)), ",")
	want := "name,email,country,defaultCurrency,defaultPaymentTerms,paymentDetails[0].label,paymentDetails[1].value,invoicePrefix,invoiceNumberFormat"
	if got != want {
		t.Fatalf("fields:\n got %s\nwant %s", got, want)
	}

	in = validInput()
	in.Email = "Name <a@b.co>" // a display name is not an address
	in.PaymentDetails = make([]PaymentLine, MaxPaymentDetails+1)
	for i := range in.PaymentDetails {
		in.PaymentDetails[i] = PaymentLine{Label: "L", Value: "V"}
	}
	Normalize(&in)
	if got := strings.Join(fields(Validate(in)), ","); got != "email,paymentDetails" {
		t.Fatalf("got %s", got)
	}
}

func TestNormalizeAddress(t *testing.T) {
	in := validInput()
	in.Address = "\n  100 Example Street \r\n Sampletown  \n\n"
	Normalize(&in)
	if in.Address != "100 Example Street\nSampletown" {
		t.Fatalf("address %q", in.Address)
	}
}

func TestMappingRoundTrip(t *testing.T) {
	in := validInput()
	Normalize(&in)
	p := UpdateParams(uuid.New(), in)
	logo := uuid.New()
	row := dbq.BusinessProfile{
		ID: p.ID, Name: p.Name, Country: p.Country, DefaultCurrency: p.DefaultCurrency,
		DefaultPaymentTerms: p.DefaultPaymentTerms, DefaultTemplateID: p.DefaultTemplateID,
		PaymentDetails: p.PaymentDetails, InvoicePrefix: p.InvoicePrefix, InvoiceNumberFormat: p.InvoiceNumberFormat,
		LogoFileID: &logo, Address: "1 Road\nTown", Tagline: "Design", TaxIDLabel: "VAT", TaxID: "123",
	}
	out := ToAPI(row, 5, 1, 2027)
	if out.Country != "DE" || out.NumberExample != "INV-2027-005" || out.LogoURL != "/api/v1/files/"+logo.String() ||
		len(out.PaymentDetails) != 1 || out.PaymentDetails[0].Value != "Example Bank" {
		t.Fatalf("ToAPI: %+v", out)
	}

	// Without a receiving account the query handle is never used.
	s, err := Snapshot(t.Context(), nil, row)
	if err != nil {
		t.Fatal(err)
	}
	if s.ProfileID != row.ID || s.Country != "DE" || len(s.PaymentDetails) != 1 || *s.LogoFileID != logo {
		t.Fatalf("snapshot: %+v", s)
	}
	party := s.Party("logo.png")
	if party.Name != "Northwind Studio" || party.TaxID != "VAT 123" || *party.Logo != "logo.png" ||
		strings.Join(party.Lines, "|") != "Design|1 Road|Town|Germany" {
		t.Fatalf("party: %+v", party)
	}

	// No country, no details.
	row.Country = nil
	row.PaymentDetails = []byte("[]")
	if out := ToAPI(row, 1, 1, 2027); out.Country != "" || out.PaymentDetails == nil || len(out.PaymentDetails) != 0 {
		t.Fatalf("empty: %+v", out)
	}
}

// pngWithBorder draws an opaque w×h box centred in a transparent canvas.
func pngWithBorder(t *testing.T, canvasW, canvasH, w, h int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, canvasW, canvasH))
	x0, y0 := (canvasW-w)/2, (canvasH-h)/2
	for y := y0; y < y0+h; y++ {
		for x := x0; x < x0+w; x++ {
			img.Set(x, y, color.NRGBA{R: 20, G: 40, B: 200, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestPrepareLogo(t *testing.T) {
	logo, err := PrepareLogo(pngWithBorder(t, 400, 200, 100, 50))
	if err != nil {
		t.Fatal(err)
	}
	if logo.ContentType != "image/png" || logo.Ext != ".png" || logo.Width != 100+2*logoTrimPadding || logo.Height != 50+2*logoTrimPadding {
		t.Fatalf("png: %s %s %dx%d", logo.ContentType, logo.Ext, logo.Width, logo.Height)
	}

	var jb bytes.Buffer
	if err := jpeg.Encode(&jb, image.NewRGBA(image.Rect(0, 0, 30, 20)), nil); err != nil {
		t.Fatal(err)
	}
	logo, err = PrepareLogo(jb.Bytes())
	if err != nil || logo.ContentType != "image/jpeg" || logo.Ext != ".jpg" || !bytes.Equal(logo.Data, jb.Bytes()) {
		t.Fatalf("jpeg: %v %+v", err, logo.ContentType)
	}

	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`)
	fakePNG := append([]byte("\x89PNG\r\n\x1a\n"), []byte("definitely not a png")...)
	truncated := pngWithBorder(t, 40, 40, 10, 10)
	truncated = truncated[:len(truncated)-30]
	for name, data := range map[string][]byte{
		"empty": nil, "svg": svg, "fake png": fakePNG, "truncated": truncated,
		"too wide": pngWithBorder(t, MaxLogoDimension+1, 1, 1, 1),
		"too big":  make([]byte, MaxLogoBytes+1),
	} {
		if _, err := PrepareLogo(data); !errors.Is(err, ErrLogo) {
			t.Errorf("%s: want ErrLogo, got %v", name, err)
		}
	}
}

func TestCountries(t *testing.T) {
	cs := Countries()
	if len(cs) < 50 {
		t.Fatalf("only %d countries", len(cs))
	}
	found := false
	for i, c := range cs {
		if i > 0 && cs[i-1].Name > c.Name {
			t.Fatalf("not sorted at %s", c.Name)
		}
		found = found || (c.Code == "DE" && c.Name == "Germany")
	}
	if !found {
		t.Fatal("DE missing")
	}
}
