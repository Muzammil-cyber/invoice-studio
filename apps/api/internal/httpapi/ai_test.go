package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"invoice-studio/api/internal/ai"
	"invoice-studio/api/internal/assistant"
	"invoice-studio/api/internal/design"
)

// newAITestServer returns a test server whose AI provider is a mock that
// answers with assistant.FixtureHandler unless a test swaps the handler.
func newAITestServer(t *testing.T) (*testServer, *ai.Mock) {
	t.Helper()
	m := ai.NewMock(assistant.FixtureHandler)
	return newTestServer(t, func(d *Deps) { d.AI = m }), m
}

func (ts *testServer) enableAI(features ...string) {
	ts.t.Helper()
	for _, f := range features {
		rec := ts.do(http.MethodPut, "/api/v1/ai/features/"+f, map[string]any{"enabled": true})
		if rec.Code != http.StatusOK {
			ts.t.Fatalf("enable %s: %d %s", f, rec.Code, rec.Body)
		}
	}
}

type aiSeed struct {
	profile, client string
}

func seedAI(t *testing.T, ts *testServer) aiSeed {
	t.Helper()
	p := invSeedProfile(t, ts, invProfileSeed{name: "Example Studio", isDefault: true})
	c := invSeedClient(t, ts, "Sample Corp", invPtr("USD"), invPtr(14))
	return aiSeed{p, c}
}

func TestAIOffWithoutProvider(t *testing.T) {
	ts := newTestServer(t)
	rec := ts.do(http.MethodGet, "/api/v1/ai/status", nil)
	st := decode[AIStatus](t, rec)
	if st.Configured || len(st.Features) != 7 || len(st.Rules) == 0 {
		t.Fatalf("status: %+v", st)
	}
	invExpect(t, ts.do(http.MethodPut, "/api/v1/ai/features/design", map[string]any{"enabled": true}), http.StatusConflict, "AI_PROVIDER")
	invExpect(t, ts.do(http.MethodPost, "/api/v1/ai/design/generate", map[string]any{"prompt": "minimal"}), http.StatusConflict, "isn't set up")
	invExpect(t, ts.do(http.MethodPost, "/api/v1/ai/test", nil), http.StatusConflict, "isn't set up")
	invExpect(t, ts.do(http.MethodPost, "/api/v1/ai/documents/extract", map[string]any{"text": "some contract text here please"}), http.StatusConflict, "isn't set up")
	if rec := ts.anon(http.MethodGet, "/api/v1/ai/status", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("AI status must need a session, got %d", rec.Code)
	}
}

func TestAISettingsAndSwitches(t *testing.T) {
	ts, _ := newAITestServer(t)
	st := decode[AIStatus](t, ts.do(http.MethodGet, "/api/v1/ai/status", nil))
	if !st.Configured || st.Provider != "mock" || st.Features[0].Enabled {
		t.Fatalf("status: %+v", st)
	}
	var design AIFeatureStatus
	for _, f := range st.Features {
		if f.Key == "design" {
			design = f
		}
	}
	if len(design.Skills) < 5 || design.Context[0].Key != "currentDesign" || !design.Context[0].Value {
		t.Fatalf("design feature: %+v", design)
	}

	// Off by default: 403 with how to turn it on.
	invExpect(t, ts.do(http.MethodPost, "/api/v1/ai/design/generate", map[string]any{"prompt": "minimal"}), http.StatusForbidden, "Settings → AI")

	rec := ts.do(http.MethodPut, "/api/v1/ai/features/finance_qa", map[string]any{"enabled": true, "context": map[string]bool{"clientNames": true}})
	fs := decode[AIFeatureStatus](t, rec)
	if !fs.Enabled || !fs.Context[0].Value {
		t.Fatalf("update: %+v", fs)
	}
	invExpect(t, ts.do(http.MethodPut, "/api/v1/ai/features/finance_qa", map[string]any{"enabled": true, "context": map[string]bool{"secrets": true}}), http.StatusUnprocessableEntity, "body.context.secrets")
	if rec := ts.do(http.MethodPut, "/api/v1/ai/features/nope", map[string]any{"enabled": true}); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("unknown feature: %d", rec.Code)
	}

	test := decode[struct {
		OK bool `json:"ok"`
	}](t, ts.do(http.MethodPost, "/api/v1/ai/test", nil))
	if !test.OK {
		t.Fatal("connection test should pass with the mock")
	}
}

func TestAIDesignGenerateModifyCritique(t *testing.T) {
	ts, m := newAITestServer(t)
	ts.enableAI("design")
	ts.createProfile("Example Studio") // setup always creates one; previews use it
	rec := ts.do(http.MethodPost, "/api/v1/ai/design/generate", map[string]any{"prompt": "Calm and minimal", "variations": 2})
	out := decode[struct {
		Proposals []AIDesignPreview `json:"proposals"`
	}](t, rec)
	if len(out.Proposals) != 2 || out.Proposals[0].Spec == nil || out.Proposals[1].Spec == nil || out.Proposals[0].Spec.Name == out.Proposals[1].Spec.Name {
		t.Fatalf("proposals: %s", rec.Body)
	}
	if ts.d.Renderer != nil && !strings.HasPrefix(out.Proposals[0].Preview, "<svg") {
		t.Errorf("expected an SVG preview")
	}
	// The design skills were loaded into the system prompt.
	if sys := m.Calls()[0].System; !strings.Contains(sys, `<skill name="designspec-authoring">`) || !strings.Contains(sys, `<skill name="typography-pairing">`) {
		t.Errorf("design skills not loaded")
	}

	base := design.Builtins()[0]
	base.ID = "my-design"
	rec = ts.do(http.MethodPost, "/api/v1/ai/design/modify", map[string]any{"spec": base, "instruction": "use navy blue"})
	mod := decode[AIDesignPreview](t, rec)
	if mod.Spec == nil || mod.Spec.Theme.Colors.Accent != "#1F3A68" || mod.Spec.ID != "my-design" || mod.Spec.Layout.Columns != base.Layout.Columns {
		t.Fatalf("modify: %s", rec.Body)
	}

	rec = ts.do(http.MethodPost, "/api/v1/ai/design/critique", map[string]any{"spec": base})
	cr := decode[assistant.AIDesignCritiqueResult](t, rec)
	if cr.Critique.Summary == "" || len(cr.Critique.Points) == 0 {
		t.Fatalf("critique: %s", rec.Body)
	}

	// With "send the design" off, modify and critique explain why they can't run.
	rec = ts.do(http.MethodPut, "/api/v1/ai/features/design", map[string]any{"enabled": true, "context": map[string]bool{"currentDesign": false}})
	if rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	invExpect(t, ts.do(http.MethodPost, "/api/v1/ai/design/modify", map[string]any{"spec": base, "instruction": "use navy blue"}), http.StatusConflict, "Send the design")
}

func TestAIDesignValidationRetry(t *testing.T) {
	ts, m := newAITestServer(t)
	ts.enableAI("design")
	good := assistant.SpecToDraft(design.Builtins()[1])
	bad := good
	bad.Page.Margins.Top = 500
	m.SetHandler(ai.Script(ai.JSONReply(bad), ai.JSONReply(good)))
	rec := ts.do(http.MethodPost, "/api/v1/ai/design/generate", map[string]any{"prompt": "anything"})
	out := decode[struct {
		Proposals []AIDesignPreview `json:"proposals"`
	}](t, rec)
	if len(out.Proposals) != 1 || out.Proposals[0].Spec == nil {
		t.Fatalf("retry should succeed: %s", rec.Body)
	}
	calls := m.Calls()
	if len(calls) != 2 || !strings.Contains(lastText(calls[1]), "page.margins.top") {
		t.Fatalf("the retry should list the problems: %+v", calls)
	}

	// Two invalid replies: the request fails with 422 and says why.
	m.SetHandler(ai.Script(ai.JSONReply(bad), ai.JSONReply(bad)))
	invExpect(t, ts.do(http.MethodPost, "/api/v1/ai/design/generate", map[string]any{"prompt": "anything"}), http.StatusUnprocessableEntity, "still had problems")

	gens := decode[assistant.AIGenerationPage](t, ts.do(http.MethodGet, "/api/v1/ai/generations?limit=10", nil))
	outcomes := []string{}
	for _, g := range gens.Items {
		outcomes = append(outcomes, g.Outcome)
	}
	if strings.Join(outcomes, ",") != "invalid,invalid,ok,invalid" {
		t.Fatalf("generation log outcomes: %v", outcomes)
	}
}

func lastText(r ai.Request) string {
	for i := len(r.Messages) - 1; i >= 0; i-- {
		if r.Messages[i].Text != "" {
			return r.Messages[i].Text
		}
	}
	return ""
}

func TestAIWriteLinesLocksAmounts(t *testing.T) {
	ts, m := newAITestServer(t)
	ts.enableAI("invoice_writing")
	s := seedAI(t, ts)
	inv := invCreate(t, ts, map[string]any{"clientId": s.client, "lines": []any{invLine("Work", "10", "95.00"), invLine("Hosting", "1", "20")}})
	body := map[string]any{"invoiceId": inv.ID, "notes": "homepage redesign and new navigation. Also hosting for December.", "lines": []any{
		map[string]any{"description": "Work", "details": "", "quantity": "10", "unit": "h", "unitPrice": "95.00"},
		map[string]any{"description": "Hosting", "details": "", "quantity": "1", "unit": "", "unitPrice": "20"},
	}}
	rec := ts.do(http.MethodPost, "/api/v1/ai/invoice-lines", body)
	res := decode[assistant.AIWriteLinesResult](t, rec)
	if len(res.Lines) != 2 || res.Lines[0].Description != "Homepage redesign and new navigation" || res.Lines[0].UnitPrice != "95.00" || res.Lines[1].Quantity != "1" {
		t.Fatalf("write lines: %s", rec.Body)
	}
	// Client names are off by default.
	if strings.Contains(lastText(m.Calls()[0]), "Sample Corp") {
		t.Error("client name sent although the context control is off")
	}

	// A model that changes a price is rejected and logged as rejected.
	m.SetHandler(func(context.Context, ai.Request) (*ai.Response, error) {
		return ai.JSONReply(map[string]any{"lines": []any{
			map[string]any{"index": 0, "description": "Design", "details": "", "quantity": "10", "unit": "h", "unitPrice": "99.00"},
			map[string]any{"index": 1, "description": "Hosting", "details": "", "quantity": "1", "unit": "", "unitPrice": "20"},
		}}), nil
	})
	invExpect(t, ts.do(http.MethodPost, "/api/v1/ai/invoice-lines", body), http.StatusUnprocessableEntity, "price 95.00 became 99.00")
	gens := decode[assistant.AIGenerationPage](t, ts.do(http.MethodGet, "/api/v1/ai/generations?limit=1", nil))
	if gens.Items[0].Outcome != "rejected" || gens.Items[0].Feature != "invoice_writing" {
		t.Fatalf("log: %+v", gens.Items[0])
	}

	issued := invIssue(t, ts, inv.ID, map[string]any{})
	body["invoiceId"] = issued.ID
	invExpect(t, ts.do(http.MethodPost, "/api/v1/ai/invoice-lines", body), http.StatusConflict, "Only drafts")
}

func TestAIUsualInvoice(t *testing.T) {
	ts, _ := newAITestServer(t)
	ts.enableAI("invoice_writing")
	s := seedAI(t, ts)
	invExpect(t, ts.do(http.MethodPost, "/api/v1/ai/clients/"+s.client+"/usual-invoice", nil), http.StatusConflict, "no issued invoices")

	inv := invCreate(t, ts, map[string]any{"clientId": s.client, "lines": []any{invLine("Retainer for November 2026", "1", "1500.00"), invLine("Support hours", "4", "80")}})
	invIssue(t, ts, inv.ID, map[string]any{})
	rec := ts.do(http.MethodPost, "/api/v1/ai/clients/"+s.client+"/usual-invoice", nil)
	p := decode[assistant.AIUsualInvoiceProposal](t, rec)
	if len(p.Lines) != 2 || p.Lines[0].Description != "Retainer for December 2026" || p.Lines[0].UnitPrice != "1500.00" || p.Lines[1].Quantity != "4" ||
		p.Currency != "USD" || p.PaymentTermsDays != 14 || len(p.BasedOn) != 1 || len(p.Changes) != 1 {
		t.Fatalf("usual invoice: %s", rec.Body)
	}
	// Nothing was saved: still one invoice.
	var n int
	_ = ts.d.DB.QueryRow(context.Background(), "SELECT count(*) FROM invoices").Scan(&n)
	if n != 1 {
		t.Fatalf("usual invoice must not save anything; %d invoices", n)
	}
	if rec := ts.do(http.MethodPost, "/api/v1/ai/clients/00000000-0000-0000-0000-000000000001/usual-invoice", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown client: %d", rec.Code)
	}
}

func TestAIReviewDraft(t *testing.T) {
	ts, _ := newAITestServer(t)
	ts.enableAI("invoice_review")
	s := seedAI(t, ts)
	ts.exec(`UPDATE business_profiles SET payment_details = '[]'`)
	inv := invCreate(t, ts, map[string]any{"clientId": s.client, "lines": []any{invLine("Work", "1", "0")}})
	rec := ts.do(http.MethodPost, "/api/v1/ai/invoices/"+inv.ID+"/review", nil)
	r := decode[assistant.AIInvoiceReview](t, rec)
	fields := map[string]bool{}
	for _, it := range r.Items {
		fields[it.Field] = true
	}
	for _, want := range []string{"lines[0].description", "lines[0].unitPrice", "client.address", "profile.paymentDetails"} {
		if !fields[want] {
			t.Errorf("review missing %s: %s", want, rec.Body)
		}
	}
	if len(r.Suggestions) != 1 || r.Suggestions[0].Current != "Work" || r.Summary == "" {
		t.Errorf("suggestions: %s", rec.Body)
	}
	// It never edits the invoice.
	after := decode[map[string]any](t, ts.do(http.MethodGet, "/api/v1/invoices/"+inv.ID, nil))
	if after["lines"].([]any)[0].(map[string]any)["description"] != "Work" {
		t.Fatal("review changed the invoice")
	}
}

func TestAIFollowUp(t *testing.T) {
	ts, _ := newAITestServer(t)
	ts.enableAI("follow_ups")
	s := seedAI(t, ts)
	inv := invCreate(t, ts, map[string]any{"clientId": s.client, "lines": []any{invLine("Design", "2", "100")}})
	invExpect(t, ts.do(http.MethodPost, "/api/v1/ai/invoices/"+inv.ID+"/follow-up", map[string]any{"kind": "reminder"}), http.StatusConflict, "Issue this invoice first")
	issued := invIssue(t, ts, inv.ID, map[string]any{})
	rec := ts.do(http.MethodPost, "/api/v1/ai/invoices/"+inv.ID+"/follow-up", map[string]any{"kind": "reminder", "tone": "firm"})
	d := decode[assistant.AIFollowUpDraft](t, rec)
	if !strings.Contains(d.Subject, *issued.Number) || !strings.Contains(d.Body, "USD 200.00") || d.Facts.Balance != "200.00" {
		t.Fatalf("follow-up: %s", rec.Body)
	}
}

func TestAIFinanceQuestionUsesTools(t *testing.T) {
	ts, m := newAITestServer(t)
	ts.enableAI("finance_qa")
	s := seedAI(t, ts)
	inv := invCreate(t, ts, map[string]any{"clientId": s.client, "lines": []any{invLine("Design", "3", "150")}})
	invIssue(t, ts, inv.ID, map[string]any{})
	rec := ts.do(http.MethodPost, "/api/v1/ai/finance/ask", map[string]any{"question": "How much is outstanding?"})
	a := decode[assistant.AIFinanceAnswer](t, rec)
	if len(a.Figures) != 1 || a.Figures[0].Amount != "450.00" || !a.Figures[0].Verified || a.ToolsUsed[0] != "outstanding_balances" || a.Period == "" {
		t.Fatalf("answer: %s", rec.Body)
	}
	calls := m.Calls()
	if len(calls) != 2 || len(calls[0].Tools) < 7 || !strings.Contains(calls[0].System, `<skill name="finance-reporting-rules">`) {
		t.Fatalf("expected a tool round trip with the finance skills: %d calls", len(calls))
	}

	// A figure that no tool returned is flagged, not trusted.
	m.SetHandler(ai.Script(ai.JSONReply(map[string]any{"answer": "About 9,999.", "period": "this year", "currencies": []string{"USD"},
		"figures": []any{map[string]any{"label": "Guess", "amount": "9999.00", "currency": "USD"}}, "assumptions": []string{}})))
	a = decode[assistant.AIFinanceAnswer](t, ts.do(http.MethodPost, "/api/v1/ai/finance/ask", map[string]any{"question": "Guess my revenue"}))
	if a.Figures[0].Verified || len(a.Assumptions) == 0 {
		t.Fatalf("unverified figure should be flagged: %+v", a)
	}
}

func TestAIDocumentTerms(t *testing.T) {
	ts, _ := newAITestServer(t)
	invExpect(t, ts.do(http.MethodPost, "/api/v1/ai/documents/extract", map[string]any{"text": "anything at all here"}), http.StatusForbidden, "turned off")
	ts.enableAI("documents")
	text := "This agreement is between Example Studio LLC and Sample Corp. The consultant will be paid USD 95.00 per hour. " +
		"Invoices are payable within 30 days of receipt. The term starts on 1 February 2027 and ends on 31 July 2027. Billing is monthly."
	rec := ts.do(http.MethodPost, "/api/v1/ai/documents/extract", map[string]any{"text": text})
	terms := decode[assistant.AIDocumentTerms](t, rec)
	if terms.RateAmount.Value != "95.00" || terms.Currency.Value != "USD" || terms.PaymentTermsDays.Value != "30" ||
		terms.StartDate.Value != "2027-02-01" || terms.EndDate.Value != "2027-07-31" || terms.BillingFrequency.Value != "monthly" ||
		!terms.Rate.ExcerptVerified || len(terms.Parties) != 2 || terms.Source != "text" {
		t.Fatalf("terms: %s", rec.Body)
	}

	pdf, err := os.ReadFile("../assistant/testdata/contract.pdf")
	if err != nil {
		t.Fatal(err)
	}
	rec = ts.aiUpload("/api/v1/ai/documents/extract-pdf", "contract.pdf", pdf)
	terms = decode[assistant.AIDocumentTerms](t, rec)
	if terms.Source != "pdf" || terms.Pages != 1 || terms.RateAmount.Value != "95.00" || !terms.PaymentTermsDays.ExcerptVerified {
		t.Fatalf("pdf terms: %s", rec.Body)
	}
	scan, err := os.ReadFile("../assistant/testdata/scan.pdf")
	if err != nil {
		t.Fatal(err)
	}
	invExpect(t, ts.aiUpload("/api/v1/ai/documents/extract-pdf", "scan.pdf", scan), http.StatusUnprocessableEntity, "Scanned documents aren't supported")
}

func (ts *testServer) aiUpload(path, name string, data []byte) *httptest.ResponseRecorder {
	ts.t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	fw, err := w.CreateFormFile("file", name)
	if err != nil {
		ts.t.Fatal(err)
	}
	_, _ = fw.Write(data)
	_ = w.Close()
	req := httptest.NewRequest(http.MethodPost, path, &buf)
	req.Header.Set("Content-Type", w.FormDataContentType())
	req.AddCookie(ts.cookie)
	rec := httptest.NewRecorder()
	ts.h.ServeHTTP(rec, req)
	return rec
}

func TestAIGenerationLogHasNoSecrets(t *testing.T) {
	m := ai.NewMock(assistant.FixtureHandler)
	ts := newTestServer(t, func(d *Deps) { d.AI = m })
	ts.enableAI("follow_ups")
	s := seedAI(t, ts)
	inv := invCreate(t, ts, map[string]any{"clientId": s.client, "lines": []any{invLine("Design", "1", "100")}})
	invIssue(t, ts, inv.ID, map[string]any{})
	ts.do(http.MethodPost, "/api/v1/ai/invoices/"+inv.ID+"/follow-up", map[string]any{"kind": "confirmation"})
	gens := decode[assistant.AIGenerationPage](t, ts.do(http.MethodGet, "/api/v1/ai/generations", nil))
	if len(gens.Items) != 1 {
		t.Fatalf("generations: %+v", gens)
	}
	g := gens.Items[0]
	var req map[string]any
	_ = json.Unmarshal(g.Request, &req)
	if g.Feature != "follow_ups" || g.Outcome != "ok" || req["instructions"] == "" || req["outputSchema"] != "follow_up" {
		t.Fatalf("log entry: %+v", g)
	}
	if strings.Contains(string(g.Request), "Sample Corp") {
		t.Error("client name logged/sent although the context control is off")
	}
}
