package httpapi

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"invoice-studio/api/internal/business"
	"invoice-studio/api/internal/design"
)

type problem struct {
	Status int    `json:"status"`
	Detail string `json:"detail"`
	Errors []struct {
		Location string `json:"location"`
		Message  string `json:"message"`
	} `json:"errors"`
}

func (p problem) locations() string {
	var out []string
	for _, e := range p.Errors {
		out = append(out, e.Location)
	}
	return strings.Join(out, ",")
}

func profileBody(name string) map[string]any {
	return map[string]any{
		"name": name, "tagline": "Software engineering", "email": "hello@example.com",
		"address": "100 Example Street\nSampletown 00000", "country": "de", "taxIdLabel": "VAT", "taxId": "1234567-8",
		"defaultCurrency": "usd", "defaultPaymentTerms": 14, "defaultTemplateId": "grid",
		"paymentDetails": []map[string]string{{"label": "Bank", "value": "Example Bank"}, {"label": "IBAN", "value": "DE00 EXMP 0000"}},
		"invoicePrefix":  "INV", "invoiceNumberFormat": business.DefaultNumberFormat,
	}
}

func (ts *testServer) createProfile(name string) business.BusinessProfile {
	ts.t.Helper()
	rec := ts.do(http.MethodPost, "/api/v1/business-profiles", profileBody(name))
	if rec.Code != http.StatusCreated {
		ts.t.Fatalf("create %s: %d %s", name, rec.Code, rec.Body)
	}
	return decode[business.BusinessProfile](ts.t, rec)
}

func (ts *testServer) upload(path, filename string, data []byte) *httptest.ResponseRecorder {
	ts.t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, err := mw.CreateFormFile("file", filename)
	if err != nil {
		ts.t.Fatal(err)
	}
	_, _ = fw.Write(data)
	_ = mw.Close()
	return ts.send(http.MethodPut, path, &buf, ts.cookie, http.Header{"Content-Type": {mw.FormDataContentType()}})
}

// logoPNG is a 300×200 transparent canvas with an opaque 100×60 box in the middle.
func logoPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 300, 200))
	for y := 70; y < 130; y++ {
		for x := 100; x < 200; x++ {
			img.Set(x, y, color.NRGBA{R: 200, G: 30, B: 30, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestBusinessProfileCRUD(t *testing.T) {
	ts := newTestServer(t)

	rec := ts.do(http.MethodGet, "/api/v1/business-profiles", nil)
	if rec.Code != 200 || strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Fatalf("empty list: %d %s", rec.Code, rec.Body)
	}

	first := ts.createProfile("Northwind Studio")
	year := time.Now().Year()
	if !first.IsDefault || first.Country != "DE" || first.DefaultCurrency != "USD" || len(first.PaymentDetails) != 2 ||
		first.NumberExample != fmt.Sprintf("INV-%d-001", year) || first.LogoURL != "" {
		t.Fatalf("first profile: %+v", first)
	}
	second := ts.createProfile("Side Gig")
	if second.IsDefault {
		t.Fatal("only the first profile becomes the default")
	}

	got := decode[business.BusinessProfile](t, ts.do(http.MethodGet, "/api/v1/business-profiles/"+second.ID.String(), nil))
	if got.Name != "Side Gig" {
		t.Fatalf("get: %+v", got)
	}

	body := profileBody("Side Gig Ltd")
	body["invoicePrefix"] = "SG"
	body["invoiceNumberFormat"] = "{prefix}{seq:5}"
	body["paymentDetails"] = []map[string]string{}
	body["country"] = ""
	rec = ts.do(http.MethodPut, "/api/v1/business-profiles/"+second.ID.String(), body)
	if rec.Code != 200 {
		t.Fatalf("update: %d %s", rec.Code, rec.Body)
	}
	got = decode[business.BusinessProfile](t, rec)
	if got.Name != "Side Gig Ltd" || got.NumberExample != "SG00001" || len(got.PaymentDetails) != 0 || got.Country != "" {
		t.Fatalf("updated: %+v", got)
	}

	list := decode[[]business.BusinessProfile](t, ts.do(http.MethodGet, "/api/v1/business-profiles", nil))
	if len(list) != 2 || list[0].ID != first.ID {
		t.Fatalf("default must come first: %+v", list)
	}

	// The example continues the profile's numbering for this year.
	if _, err := ts.d.DB.Exec(t.Context(), `INSERT INTO invoice_number_sequences (business_profile_id, period, next_value) VALUES ($1, $2, 42)`, first.ID, fmt.Sprint(year)); err != nil {
		t.Fatal(err)
	}
	if got := decode[business.BusinessProfile](t, ts.do(http.MethodGet, "/api/v1/business-profiles/"+first.ID.String(), nil)); got.NumberExample != fmt.Sprintf("INV-%d-042", year) {
		t.Fatalf("continued numbering: %s", got.NumberExample)
	}

	missing := "/api/v1/business-profiles/00000000-0000-0000-0000-000000000001"
	if rec := ts.do(http.MethodGet, missing, nil); rec.Code != 404 {
		t.Fatalf("missing: %d", rec.Code)
	}
	if rec := ts.do(http.MethodPut, missing, profileBody("x")); rec.Code != 404 {
		t.Fatalf("update missing: %d", rec.Code)
	}
	if rec := ts.do(http.MethodGet, "/api/v1/business-profiles/not-a-uuid", nil); rec.Code != 422 {
		t.Fatalf("bad id: %d", rec.Code)
	}
	type example struct {
		Valid   bool   `json:"valid"`
		Example string `json:"example"`
		Message string `json:"message"`
	}
	ex := decode[example](t, ts.do(http.MethodGet, "/api/v1/business-profiles/number-example?format=%7Bprefix%7D-%7Bseq:4%7D&prefix=Q&profileId="+second.ID.String(), nil))
	if !ex.Valid || ex.Example != "Q-0001" {
		t.Fatalf("number example: %+v", ex)
	}
	ex = decode[example](t, ts.do(http.MethodGet, "/api/v1/business-profiles/number-example?format=%7Byear%7D", nil))
	if ex.Valid || !strings.Contains(ex.Message, "{seq}") {
		t.Fatalf("bad number example: %+v", ex)
	}
	if rec := ts.do(http.MethodGet, "/api/v1/countries", nil); rec.Code != 200 || !strings.Contains(rec.Body.String(), `{"code":"DE","name":"Germany"}`) {
		t.Fatalf("countries: %d", rec.Code)
	}
	if rec := ts.anon(http.MethodGet, "/api/v1/business-profiles", nil); rec.Code != 401 {
		t.Fatalf("signed out: %d", rec.Code)
	}
}

func TestBusinessProfileValidation(t *testing.T) {
	ts := newTestServer(t)
	body := profileBody(" ")
	body["email"] = "nope"
	body["country"] = "ZZ"
	body["defaultCurrency"] = "ABC"
	body["defaultTemplateId"] = "fancy"
	body["paymentDetails"] = []map[string]string{{"label": "Bank", "value": ""}}
	body["invoiceNumberFormat"] = "{prefix}-{month}"
	rec := ts.do(http.MethodPost, "/api/v1/business-profiles", body)
	if rec.Code != 422 {
		t.Fatalf("want 422, got %d %s", rec.Code, rec.Body)
	}
	p := decode[problem](t, rec)
	want := "body.name,body.email,body.country,body.defaultCurrency,body.paymentDetails[0].value,body.invoiceNumberFormat,body.defaultTemplateId"
	if p.locations() != want {
		t.Fatalf("locations:\n got %s\nwant %s", p.locations(), want)
	}

	// Schema limits are checked by Huma with the same location style.
	body = profileBody("ok")
	body["defaultPaymentTerms"] = 400
	rows := make([]map[string]string, 13)
	for i := range rows {
		rows[i] = map[string]string{"label": "L", "value": "V"}
	}
	body["paymentDetails"] = rows
	rec = ts.do(http.MethodPost, "/api/v1/business-profiles", body)
	if p := decode[problem](t, rec); rec.Code != 422 || !strings.Contains(p.locations(), "body.defaultPaymentTerms") || !strings.Contains(p.locations(), "body.paymentDetails") {
		t.Fatalf("schema limits: %d %s", rec.Code, rec.Body)
	}
}

func TestBusinessDefaultAndArchive(t *testing.T) {
	ts := newTestServer(t)
	a := ts.createProfile("A")
	b := ts.createProfile("B")
	path := func(id fmt.Stringer, action string) string {
		return "/api/v1/business-profiles/" + id.String() + "/" + action
	}

	// The default can't be archived.
	rec := ts.do(http.MethodPost, path(a.ID, "archive"), nil)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "default") {
		t.Fatalf("archive default: %d %s", rec.Code, rec.Body)
	}

	// Switching the default clears the old one atomically.
	rec = ts.do(http.MethodPost, path(b.ID, "default"), nil)
	if rec.Code != 200 || !decode[business.BusinessProfile](t, rec).IsDefault {
		t.Fatalf("make default: %d %s", rec.Code, rec.Body)
	}
	list := decode[[]business.BusinessProfile](t, ts.do(http.MethodGet, "/api/v1/business-profiles", nil))
	if len(list) != 2 || list[0].ID != b.ID || !list[0].IsDefault || list[1].IsDefault {
		t.Fatalf("after switch: %+v", list)
	}
	// Making the default the default again is harmless.
	if rec := ts.do(http.MethodPost, path(b.ID, "default"), nil); rec.Code != 200 {
		t.Fatalf("re-default: %d %s", rec.Code, rec.Body)
	}

	// Now A can be archived; it disappears from the default list.
	rec = ts.do(http.MethodPost, path(a.ID, "archive"), nil)
	if rec.Code != 200 || decode[business.BusinessProfile](t, rec).ArchivedAt == nil {
		t.Fatalf("archive: %d %s", rec.Code, rec.Body)
	}
	if list := decode[[]business.BusinessProfile](t, ts.do(http.MethodGet, "/api/v1/business-profiles", nil)); len(list) != 1 {
		t.Fatalf("archived must be hidden: %d", len(list))
	}
	if list := decode[[]business.BusinessProfile](t, ts.do(http.MethodGet, "/api/v1/business-profiles?archived=true", nil)); len(list) != 2 {
		t.Fatalf("archived=true: %d", len(list))
	}
	// An archived profile can't become the default.
	if rec := ts.do(http.MethodPost, path(a.ID, "default"), nil); rec.Code != http.StatusConflict {
		t.Fatalf("default archived: %d %s", rec.Code, rec.Body)
	}
	rec = ts.do(http.MethodPost, path(a.ID, "unarchive"), nil)
	if rec.Code != 200 || decode[business.BusinessProfile](t, rec).ArchivedAt != nil {
		t.Fatalf("unarchive: %d %s", rec.Code, rec.Body)
	}
	missing := "00000000-0000-0000-0000-000000000001"
	for _, action := range []string{"archive", "unarchive", "default"} {
		if rec := ts.do(http.MethodPost, "/api/v1/business-profiles/"+missing+"/"+action, nil); rec.Code != 404 {
			t.Fatalf("%s missing: %d %s", action, rec.Code, rec.Body)
		}
	}
}

func TestBusinessLogo(t *testing.T) {
	ts := newTestServer(t)
	p := ts.createProfile("Logo Co")
	logoPath := "/api/v1/business-profiles/" + p.ID.String() + "/logo"

	rec := ts.upload(logoPath, "my logo.png", logoPNG(t))
	if rec.Code != 200 {
		t.Fatalf("upload: %d %s", rec.Code, rec.Body)
	}
	got := decode[business.BusinessProfile](t, rec)
	if got.LogoFileID == nil || got.LogoURL != "/api/v1/files/"+got.LogoFileID.String() {
		t.Fatalf("logo url: %+v", got)
	}

	rec = ts.do(http.MethodGet, got.LogoURL, nil)
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "image/png" ||
		rec.Header().Get("X-Content-Type-Options") != "nosniff" ||
		!strings.Contains(rec.Header().Get("Cache-Control"), "immutable") ||
		rec.Header().Get("Content-Disposition") != `inline; filename="my logo.png"` {
		t.Fatalf("download: %d %v", rec.Code, rec.Header())
	}
	img, err := png.Decode(rec.Body)
	if err != nil {
		t.Fatal(err)
	}
	// The transparent border was trimmed to the box plus a small margin.
	if b := img.Bounds(); b.Dx() >= 300 || b.Dx() < 100 || b.Dx() > 120 || b.Dy() < 60 || b.Dy() > 80 {
		t.Fatalf("not trimmed: %v", b)
	}
	if rec := ts.anon(http.MethodGet, got.LogoURL, nil); rec.Code != 401 {
		t.Fatalf("files need a session: %d", rec.Code)
	}
	if rec := ts.do(http.MethodGet, "/api/v1/files/00000000-0000-0000-0000-000000000001", nil); rec.Code != 404 {
		t.Fatalf("missing file: %d", rec.Code)
	}

	// JPEG is accepted as is.
	var jb bytes.Buffer
	if err := jpeg.Encode(&jb, image.NewRGBA(image.Rect(0, 0, 40, 20)), nil); err != nil {
		t.Fatal(err)
	}
	rec = ts.upload(logoPath, "logo.jpeg", jb.Bytes())
	if rec.Code != 200 {
		t.Fatalf("jpeg: %d %s", rec.Code, rec.Body)
	}
	jp := decode[business.BusinessProfile](t, rec)
	if rec := ts.do(http.MethodGet, jp.LogoURL, nil); rec.Header().Get("Content-Type") != "image/jpeg" {
		t.Fatalf("jpeg type: %v", rec.Header())
	}
	// The previous logo file stays available (issued invoices may use it).
	if rec := ts.do(http.MethodGet, got.LogoURL, nil); rec.Code != 200 {
		t.Fatalf("old logo: %d", rec.Code)
	}

	// Refused: SVG, a file that only looks like a PNG, huge dimensions, no file.
	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"/>`)
	fake := append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte("x"), 100)...)
	var huge bytes.Buffer
	if err := png.Encode(&huge, image.NewGray(image.Rect(0, 0, 4001, 2))); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		file string
		data []byte
	}{"svg": {"logo.svg", svg}, "fake png": {"logo.png", fake}, "huge": {"wide.png", huge.Bytes()}} {
		rec := ts.upload(logoPath, c.file, c.data)
		if rec.Code != 422 || !strings.Contains(rec.Body.String(), "body.file") {
			t.Errorf("%s: want 422 at body.file, got %d %s", name, rec.Code, rec.Body)
		}
	}
	if rec := ts.upload("/api/v1/business-profiles/00000000-0000-0000-0000-000000000001/logo", "l.png", logoPNG(t)); rec.Code != 404 {
		t.Fatalf("upload to missing profile: %d", rec.Code)
	}

	rec = ts.do(http.MethodDelete, logoPath, nil)
	if rec.Code != 200 || decode[business.BusinessProfile](t, rec).LogoURL != "" {
		t.Fatalf("delete logo: %d %s", rec.Code, rec.Body)
	}
}

func TestDesignPreviewUsesBusiness(t *testing.T) {
	ts := newTestServer(t)
	ts.requireRenderer()
	spec, _ := design.Builtin("grid")

	type previewOut struct {
		Pages    []string `json:"pages"`
		Business *struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"business"`
	}
	// No profile (a half-set-up install): there is no sample business to fall back to.
	rec := ts.do(http.MethodPost, "/api/v1/design/preview", map[string]any{"spec": spec})
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "Finish setup") {
		t.Fatalf("no profile: %d %s", rec.Code, rec.Body.String()[:min(300, rec.Body.Len())])
	}

	def := ts.createProfile("Zephyr Quill Works")
	other := ts.createProfile("Marigold Ledger Co")
	if rec := ts.upload("/api/v1/business-profiles/"+def.ID.String()+"/logo", "logo.png", logoPNG(t)); rec.Code != 200 {
		t.Fatalf("upload: %d %s", rec.Code, rec.Body)
	}

	// Omitted: the default profile, with its logo.
	rec = ts.do(http.MethodPost, "/api/v1/design/preview", map[string]any{"spec": spec})
	out := decode[previewOut](t, rec)
	if rec.Code != 200 || out.Business == nil || out.Business.ID != def.ID.String() || out.Business.Name != def.Name {
		t.Fatalf("default preview: %d %+v", rec.Code, out.Business)
	}
	svg := strings.Join(out.Pages, "")
	if !strings.Contains(svg, "<image") {
		t.Fatal("logo not rendered")
	}

	// Asked for: that profile.
	rec = ts.do(http.MethodPost, "/api/v1/design/preview", map[string]any{"spec": spec, "businessProfileId": other.ID})
	out = decode[previewOut](t, rec)
	if rec.Code != 200 || out.Business == nil || out.Business.Name != other.Name {
		t.Fatalf("chosen preview: %d %+v", rec.Code, out.Business)
	}
	// It has no logo, so the sample's logo must be gone too.
	if strings.Contains(strings.Join(out.Pages, ""), "<image") {
		t.Fatal("sample logo still shown for a profile without a logo")
	}

	rec = ts.do(http.MethodPost, "/api/v1/design/preview", map[string]any{"spec": spec, "businessProfileId": "00000000-0000-0000-0000-000000000001"})
	if rec.Code != 422 || !strings.Contains(rec.Body.String(), "body.businessProfileId") {
		t.Fatalf("unknown profile: %d %s", rec.Code, rec.Body)
	}

	rec = ts.do(http.MethodPost, "/api/v1/design/pdf", map[string]any{"spec": spec, "businessProfileId": other.ID})
	if rec.Code != 200 || rec.Header().Get("X-Business-Profile-Id") != other.ID.String() || !strings.HasPrefix(rec.Body.String(), "%PDF-") {
		t.Fatalf("pdf: %d %v", rec.Code, rec.Header())
	}
}
