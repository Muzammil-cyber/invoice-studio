package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	aifiles "invoice-studio/api/ai"
	"invoice-studio/api/internal/ai"
	"invoice-studio/api/internal/design"
)

func TestDraftRoundTripsEveryBuiltin(t *testing.T) {
	for _, b := range design.Builtins() {
		s := DraftToSpec(SpecToDraft(b))
		s.ID = b.ID // ids aren't part of the draft; the caller keeps them
		if issues := CheckSpec(s); design.HasErrors(issues) {
			t.Errorf("%s: round trip has errors: %v", b.ID, issues)
		}
		a, _ := json.Marshal(b)
		c, _ := json.Marshal(s)
		var x, y any
		_ = json.Unmarshal(a, &x)
		_ = json.Unmarshal(c, &y)
		if !jsonEqual(x, y) {
			t.Errorf("%s: round trip changed the spec\nbefore %s\nafter  %s", b.ID, a, c)
		}
	}
}

func jsonEqual(a, b any) bool {
	ra, _ := json.Marshal(a)
	rb, _ := json.Marshal(b)
	return string(ra) == string(rb)
}

func TestCheckSpecCatchesOutOfRangeValues(t *testing.T) {
	bad := design.Builtins()[0]
	bad.Page.Margins.Top = 500
	bad.Theme.Colors.Text = "red"
	msgs := issueList(CheckSpec(bad))
	for _, want := range []string{"page.margins.top", "theme.colors.text"} {
		if !strings.Contains(msgs, want) {
			t.Errorf("issues missing %s:\n%s", want, msgs)
		}
	}
}

// People may keep low contrast in their own designs, but an AI proposal with
// unreadable text is sent back for a fix.
func TestCheckSpecRejectsUnreadableColours(t *testing.T) {
	s := design.Builtins()[0]
	s.Theme.Colors.Text = "#F5F5F5"
	if design.HasErrors(design.Validate(s)) {
		t.Fatal("a person's low-contrast design should only be warned about")
	}
	if !design.HasErrors(CheckSpec(s)) {
		t.Fatal("an AI design with unreadable text should fail its check")
	}
}

// The designspec-authoring skill documents every component type, variant and
// font; this fails when the registry changes and the skill doesn't.
func TestDesignSkillCoversRegistry(t *testing.T) {
	skills, err := ai.LoadSkills(aifiles.Skills, "skills")
	if err != nil {
		t.Fatal(err)
	}
	sk := skills["designspec-authoring"]
	body := sk.Body
	for _, ct := range design.Registry() {
		if !strings.Contains(body, "`"+ct.Type+"`") {
			t.Errorf("designspec-authoring doesn't mention component %q", ct.Type)
		}
		for _, v := range ct.Variants {
			if !strings.Contains(body, v) {
				t.Errorf("designspec-authoring doesn't mention %s variant %q", ct.Type, v)
			}
		}
		for p := range ct.Props {
			if !strings.Contains(body, p) {
				t.Errorf("designspec-authoring doesn't mention %s prop %q", ct.Type, p)
			}
		}
	}
	for _, f := range design.BundledFonts {
		if !strings.Contains(body, f) {
			t.Errorf("designspec-authoring doesn't mention font %q", f)
		}
	}
	for _, f := range Features {
		if _, err := skills.Pick(f.Skills...); err != nil {
			t.Errorf("feature %s: %v", f.Key, err)
		}
	}
}

func TestVerifyLocked(t *testing.T) {
	orig := []AILineText{{Description: "a", Quantity: "2", Unit: "h", UnitPrice: "50.00"}, {Description: "b", Quantity: "1", UnitPrice: "10"}}
	ok := []modelLine{{Index: 0, Description: "Design", Quantity: "2.0", Unit: "h", UnitPrice: "50"}, {Index: 1, Description: "Hosting", Quantity: "1", UnitPrice: "10.00"}}
	lines, problem := verifyLocked(orig, ok)
	if problem != "" || lines[0].Description != "Design" || lines[0].UnitPrice != "50.00" || lines[1].Quantity != "1" {
		t.Fatalf("equal figures should pass and keep the original strings: %q %+v", problem, lines)
	}
	for name, got := range map[string][]modelLine{
		"price":   {{Index: 0, Quantity: "2", Unit: "h", UnitPrice: "55"}, ok[1]},
		"qty":     {{Index: 0, Quantity: "3", Unit: "h", UnitPrice: "50"}, ok[1]},
		"unit":    {{Index: 0, Quantity: "2", Unit: "day", UnitPrice: "50"}, ok[1]},
		"missing": {ok[0]},
		"order":   {ok[1], ok[0]},
	} {
		if _, p := verifyLocked(orig, got); p == "" {
			t.Errorf("%s change should be rejected", name)
		}
	}
}

func TestPDFText(t *testing.T) {
	data, err := os.ReadFile("testdata/contract.pdf")
	if err != nil {
		t.Fatal(err)
	}
	text, pages, err := PDFText(context.Background(), data)
	if err != nil || pages != 1 {
		t.Fatalf("contract: %d %v", pages, err)
	}
	for _, want := range []string{"Example Studio LLC and Sample Corp.", "USD 95.00 per hour", "within 30 days"} {
		if !strings.Contains(text, want) {
			t.Errorf("text missing %q:\n%s", want, text)
		}
	}
	scan, err := os.ReadFile("testdata/scan.pdf")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := PDFText(context.Background(), scan); !errors.Is(err, ErrScannedPDF) || !strings.Contains(err.Error(), "Scanned documents aren't supported") {
		t.Fatalf("scan: want ErrScannedPDF, got %v", err)
	}
	if _, _, err := PDFText(context.Background(), []byte("hello")); err == nil || !strings.Contains(err.Error(), "isn't a PDF") {
		t.Fatalf("not a PDF: %v", err)
	}
	if _, _, err := PDFText(context.Background(), []byte("%PDF-1.7\ngarbage")); err == nil {
		t.Fatal("a damaged PDF should fail")
	}
	big := make([]byte, MaxDocumentBytes+1)
	if _, _, err := PDFText(context.Background(), big); err == nil || !strings.Contains(err.Error(), "larger than") {
		t.Fatalf("too big: %v", err)
	}
}

func TestFixtureDesignsAreValid(t *testing.T) {
	for i := 1; i <= 3; i++ {
		res, err := FixtureHandler(context.Background(), ai.Request{
			Messages: []ai.Message{{Role: ai.RoleUser, Text: "brief\n\nThis is variation " + string(rune('0'+i)) + " of 3."}},
			Output:   &ai.OutputSchema{Name: "invoice_design"},
		})
		if err != nil {
			t.Fatal(err)
		}
		var d DesignDraft
		if err := json.Unmarshal([]byte(res.Text), &d); err != nil {
			t.Fatal(err)
		}
		if issues := CheckSpec(DraftToSpec(d)); design.HasErrors(issues) {
			t.Errorf("variation %d invalid: %v", i, issues)
		}
	}
}

func TestDesignSchemaFitsStructuredOutputLimits(t *testing.T) {
	raw, _ := json.Marshal(designSchema)
	s := string(raw)
	for _, banned := range []string{`"minimum"`, `"maximum"`, `"additionalProperties":true`} {
		if strings.Contains(s, banned) {
			t.Errorf("design schema uses %s, which structured output doesn't support", banned)
		}
	}
}

func TestNextMonth(t *testing.T) {
	got, changes := nextMonth("Retainer for December 2026")
	if got != "Retainer for January 2027" || len(changes) != 1 {
		t.Fatalf("%q %v", got, changes)
	}
}
