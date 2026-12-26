package assistant

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"invoice-studio/api/internal/ai"
	"invoice-studio/api/internal/design"
)

// FixtureHandler answers requests for AI_PROVIDER=mock. It exists only so
// automated tests (Playwright, local development) can exercise every AI
// feature without a network or an API key. Replies are canned but follow
// each feature's rules: locked figures are copied, excerpts are real.
// Never use the mock provider in production: it does not call any model.
func FixtureHandler(_ context.Context, req ai.Request) (*ai.Response, error) {
	last := lastUserText(req.Messages)
	if req.Output == nil {
		return &ai.Response{Text: "OK", Stop: ai.StopEnd, Usage: ai.Usage{InputTokens: 12, OutputTokens: 1}}, nil
	}
	switch req.Output.Name {
	case "invoice_design":
		return ai.JSONReply(fixtureDesign(last)), nil
	case "design_critique":
		return ai.JSONReply(AIDesignCritique{
			Summary: "A clear, calm layout; the totals could stand out more.",
			Points: []AICritiquePoint{
				{Kind: "strength", Area: "hierarchy", Message: "The invoice number and amount due are easy to find.", Path: ""},
				{Kind: "suggestion", Area: "typography", Message: "Make the total one step larger than the line items so it reads first.", Path: "theme.fontSizes"},
			},
		}), nil
	case "invoice_lines":
		var lines []modelLine
		_ = json.Unmarshal([]byte(after(last, "Lines (index, current wording and locked figures):\n")), &lines)
		notes := strings.TrimSpace(between(last, "<notes>\n", "\n</notes>"))
		for i := range lines {
			lines[i].Description = fixtureTitle(notes, i)
			lines[i].Details = "Written from your notes."
		}
		return ai.JSONReply(modelLines{Lines: lines}), nil
	case "usual_invoice":
		var lines []modelLine
		_ = json.Unmarshal([]byte(after(last, "Lines of the most recent invoice to update:\n")), &lines)
		out := usualOutput{Lines: lines, Changes: []string{}}
		for i := range out.Lines {
			nd, c := nextMonth(out.Lines[i].Description)
			out.Lines[i].Description = nd
			out.Changes = append(out.Changes, c...)
		}
		return ai.JSONReply(out), nil
	case "invoice_review":
		var ro reviewOutput
		ro.Summary = "Mostly ready; a couple of details would help the client."
		if strings.Contains(last, "0. description=") {
			ro.Suggestions = append(ro.Suggestions, struct {
				LineIndex int    `json:"lineIndex"`
				Suggested string `json:"suggested" doc:"A clearer description using only facts on the invoice"`
				Reason    string `json:"reason"`
			}{0, "Design work as agreed, with deliverables listed in the details", "Names the work so the client's accounts team can match it."})
		}
		return ai.JSONReply(ro), nil
	case "follow_up":
		number := lineValue(last, "- number: ")
		balance := lineValue(last, "- balance due: ")
		total := lineValue(last, "- total: ")
		kind := lineValue(last, "Kind: ")
		out := followUpOutput{}
		switch kind {
		case FollowUpThankYou:
			out.Subject = "Thank you for paying invoice " + number
			out.Body = "Hello,\n\nThank you for your payment of invoice " + number + " (" + total + "). It's been received and your account is up to date.\n\nThanks again."
		case FollowUpConfirmation:
			out.Subject = "Invoice " + number
			out.Body = "Hello,\n\nPlease find invoice " + number + " for " + total + " attached. It's due on " + lineValue(last, "- due date: ") + ".\n\nThank you."
		default:
			out.Subject = "Reminder: invoice " + number
			out.Body = "Hello,\n\nThis is a reminder that invoice " + number + " has a balance of " + balance + " due on " + lineValue(last, "- due date: ") + ".\n\nThank you."
		}
		return ai.JSONReply(out), nil
	case "finance_answer":
		result := lastToolResult(req.Messages)
		if result == "" {
			name, input := fixtureFinanceTool(between(last, "<question>\n", "\n</question>"))
			return ai.ToolReply("fixture-1", name, input), nil
		}
		if !strings.Contains(result, `"outstanding"`) {
			return ai.JSONReply(fixtureFinanceAnswer(result)), nil
		}
		var r struct {
			AsOf       string `json:"asOf"`
			Currencies []struct {
				Currency    string `json:"currency"`
				Outstanding string `json:"outstanding"`
			} `json:"currencies"`
		}
		_ = json.Unmarshal([]byte(result), &r)
		var out financeOutput
		out.Period = "As of " + r.AsOf
		out.Currencies = []string{}
		out.Assumptions = []string{"Only issued invoices count; drafts and void invoices are excluded."}
		if len(r.Currencies) == 0 {
			out.Answer = "Nothing is outstanding: every issued invoice is paid."
		} else {
			c := r.Currencies[0]
			out.Answer = fmt.Sprintf("%s %s is outstanding across your issued invoices.", c.Currency, c.Outstanding)
			out.Currencies = append(out.Currencies, c.Currency)
			out.Figures = append(out.Figures, struct {
				Label    string `json:"label"`
				Amount   string `json:"amount" doc:"Copied exactly from a tool result"`
				Currency string `json:"currency"`
			}{"Outstanding", c.Outstanding, c.Currency})
		}
		return ai.JSONReply(out), nil
	case "expense_categories":
		return ai.JSONReply(fixtureCategories(last)), nil
	case "document_terms":
		return ai.JSONReply(fixtureTerms(between(last, "<document>\n", "\n</document>"))), nil
	}
	return &ai.Response{Text: "{}", Stop: ai.StopEnd}, nil
}

func lastUserText(msgs []ai.Message) string {
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == ai.RoleUser && msgs[i].Text != "" {
			return msgs[i].Text
		}
	}
	return ""
}

func lastToolResult(msgs []ai.Message) string {
	for i := len(msgs) - 1; i >= 0; i-- {
		for _, r := range msgs[i].ToolResults {
			return r.Content
		}
	}
	return ""
}

func after(s, marker string) string {
	if i := strings.Index(s, marker); i >= 0 {
		return s[i+len(marker):]
	}
	return ""
}

func between(s, start, end string) string {
	rest := after(s, start)
	if i := strings.Index(rest, end); i >= 0 {
		return rest[:i]
	}
	return rest
}

func lineValue(s, prefix string) string {
	v := after(s, prefix)
	if i := strings.IndexByte(v, '\n'); i >= 0 {
		v = v[:i]
	}
	return strings.TrimSpace(v)
}

func fixtureTitle(notes string, i int) string {
	first := notes
	if j := strings.IndexAny(first, ".\n"); j >= 0 {
		first = first[:j]
	}
	first = strings.TrimSpace(first)
	if first == "" {
		first = "Work as described"
	}
	r := []rune(first)
	if len(r) > 60 {
		r = r[:60]
	}
	title := strings.ToUpper(string(r[:1])) + string(r[1:])
	if i > 0 {
		title = fmt.Sprintf("%s (part %d)", title, i+1)
	}
	return title
}

var months = []string{"January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"}

var reMonthYear = regexp.MustCompile(`\b(January|February|March|April|May|June|July|August|September|October|November|December)(\s+(\d{4}))?\b`)

func nextMonth(s string) (string, []string) {
	var changes []string
	out := reMonthYear.ReplaceAllStringFunc(s, func(m string) string {
		parts := reMonthYear.FindStringSubmatch(m)
		idx := 0
		for i, name := range months {
			if name == parts[1] {
				idx = i
			}
		}
		next := months[(idx+1)%12]
		repl := next
		if parts[3] != "" {
			year := 0
			_, _ = fmt.Sscanf(parts[3], "%d", &year)
			if idx == 11 {
				year++
			}
			repl = fmt.Sprintf("%s %d", next, year)
		}
		changes = append(changes, m+" → "+repl)
		return repl
	})
	return out, changes
}

func fixtureDesign(msg string) DesignDraft {
	builtins := design.Builtins()
	var d DesignDraft
	if cur := between(msg, "<current-design>\n", "\n</current-design>"); cur != "" && json.Unmarshal([]byte(cur), &d) == nil {
		d.Theme.Colors.Accent = "#1F3A68"
		d.Rationale = "Changed the accent colour to navy as asked and kept everything else the same."
		return d
	}
	pick := 0
	for i := range 3 {
		if strings.Contains(msg, fmt.Sprintf("variation %d of", i+1)) {
			pick = i
		}
	}
	b := builtins[pick%len(builtins)]
	d = SpecToDraft(b)
	d.Name = fmt.Sprintf("AI design %d", pick+1)
	d.Description = "Generated for testing from the " + b.Name + " template."
	d.Rationale = "Based on the " + b.Name + " layout, which suits the brief."
	return d
}

var (
	reFixtureRate  = regexp.MustCompile(`(USD|EUR|GBP|CAD|AUD)\s?(\d+(?:\.\d+)?) per (hour|day|week|month)`)
	reFixtureDays  = regexp.MustCompile(`within (\d{1,3}) days`)
	reFixtureMonth = regexp.MustCompile(`(?i)\b(monthly|weekly|quarterly)\b`)
	reFixtureDate  = regexp.MustCompile(`(\d{1,2}) (January|February|March|April|May|June|July|August|September|October|November|December) (\d{4})`)
	reFixtureParty = regexp.MustCompile(`between (.+?) and (.+?)\.`)
)

func fixtureTerms(doc string) docOutput {
	out := docOutput{Parties: []docField{}, Notes: []docField{}, Warnings: []string{}}
	if m := reFixtureParty.FindStringSubmatch(doc); m != nil {
		out.Parties = append(out.Parties, docField{m[1], m[0]}, docField{m[2], m[0]})
	}
	if m := reFixtureRate.FindStringSubmatch(doc); m != nil {
		out.Rate = docField{m[2] + " per " + m[3], m[0]}
		out.RateAmount = docField{m[2], m[0]}
		out.RateUnit = docField{m[3], m[0]}
		out.Currency = docField{m[1], m[0]}
	}
	if m := reFixtureDays.FindStringSubmatch(doc); m != nil {
		out.PaymentTermsDays = docField{m[1], m[0]}
	}
	if m := reFixtureMonth.FindStringSubmatch(doc); m != nil {
		out.BillingFrequency = docField{strings.ToLower(m[1]), m[0]}
	}
	dates := reFixtureDate.FindAllStringSubmatch(doc, 2)
	for i, m := range dates {
		mon := 0
		for j, name := range months {
			if name == m[2] {
				mon = j + 1
			}
		}
		day := 0
		_, _ = fmt.Sscanf(m[1], "%d", &day)
		f := docField{fmt.Sprintf("%s-%02d-%02d", m[3], mon, day), m[0]}
		if i == 0 {
			out.StartDate = f
		} else {
			out.EndDate = f
		}
	}
	return out
}

// fixtureFinanceTool picks a finance tool from words in the question.
func fixtureFinanceTool(question string) (string, map[string]any) {
	q := strings.ToLower(question)
	switch {
	case strings.Contains(q, "expense") || strings.Contains(q, "spend") || strings.Contains(q, "spent"):
		return "expense_totals", map[string]any{"groupBy": "category"}
	case strings.Contains(q, "fee"):
		return "fees", map[string]any{}
	case strings.Contains(q, "fx") || strings.Contains(q, "exchange"):
		return "fx_gains_losses", map[string]any{"entries": false}
	case strings.Contains(q, "transfer") || strings.Contains(q, "conversion") || strings.Contains(q, "convert"):
		return "transfers_and_conversions", map[string]any{}
	case strings.Contains(q, "transaction") || strings.Contains(q, "deposit") || strings.Contains(q, "withdraw"):
		return "account_transactions", map[string]any{}
	case strings.Contains(q, "balance") || strings.Contains(q, "account"):
		return "list_accounts", map[string]any{}
	case strings.Contains(q, "hour") || strings.Contains(q, "time"):
		return "time_logged", map[string]any{}
	case strings.Contains(q, "project"):
		return "projects_summary", map[string]any{}
	}
	return "outstanding_balances", map[string]any{"currency": ""}
}

var fixtureAmountKeys = []string{"amount", "total", "balance", "net", "moneyIn", "unbilledAmount", "billedAmount"}

// fixtureFinanceAnswer reports the first per-currency figure in a tool
// result, copied exactly, so the answer verifies against the result.
func fixtureFinanceAnswer(result string) financeOutput {
	var v any
	_ = json.Unmarshal([]byte(result), &v)
	out := financeOutput{Currencies: []string{}, Assumptions: []string{"Figures are per currency; different currencies are never added together."}}
	if m, ok := v.(map[string]any); ok {
		if dr, ok := m["dateRange"].(map[string]any); ok {
			out.Period = fmt.Sprintf("%v to %v", dr["from"], dr["to"])
		} else if a, ok := m["asOf"].(string); ok {
			out.Period = "As of " + a
		}
	}
	cur, amt, label := findFigure(v)
	if cur == "" {
		out.Answer = "There's nothing recorded for this period."
		return out
	}
	out.Answer = fmt.Sprintf("%s %s (%s).", cur, amt, label)
	out.Currencies = append(out.Currencies, cur)
	out.Figures = append(out.Figures, struct {
		Label    string `json:"label"`
		Amount   string `json:"amount" doc:"Copied exactly from a tool result"`
		Currency string `json:"currency"`
	}{label, amt, cur})
	return out
}

func findFigure(v any) (cur, amount, label string) {
	switch x := v.(type) {
	case map[string]any:
		if c, ok := x["currency"].(string); ok {
			for _, k := range fixtureAmountKeys {
				if a, ok := x[k].(string); ok && a != "" {
					l := k
					for _, lk := range []string{"group", "account", "project", "kind"} {
						if g, ok := x[lk].(string); ok && g != "" {
							l = g
							break
						}
					}
					return c, a, l
				}
			}
		}
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if c, a, l := findFigure(x[k]); c != "" {
				return c, a, l
			}
		}
	case []any:
		for _, e := range x {
			if c, a, l := findFigure(e); c != "" {
				return c, a, l
			}
		}
	}
	return "", "", ""
}

var fixtureCategoryWords = []struct{ words, category string }{
	{"software|subscription|saas|hosting|domain|github|figma|license|cloud", "Software"},
	{"train|flight|taxi|hotel|airline|uber|rail|fuel|parking", "Travel"},
	{"coffee|lunch|dinner|restaurant|meal", "Meals"},
	{"laptop|monitor|keyboard|phone|hardware|camera", "Equipment"},
	{"office|paper|printer|stationery|desk", "Office supplies"},
	{"course|book|conference|training|workshop", "Training"},
}

// fixtureCategories suggests categories from keywords, preferring the
// existing categories listed in the request.
func fixtureCategories(msg string) categorizeOutput {
	var existing []string
	for _, l := range strings.Split(between(msg, "Existing categories (use these exactly when one fits):\n", "\n\n"), "\n") {
		if c, ok := strings.CutPrefix(l, "- "); ok {
			existing = append(existing, c)
		}
	}
	out := categorizeOutput{}
	for _, line := range strings.Split(between(msg, "<expenses>\n", "</expenses>"), "\n") {
		var e struct{ Ref, Vendor, Description string }
		if json.Unmarshal([]byte(line), &e) != nil || e.Ref == "" {
			continue
		}
		text := strings.ToLower(e.Vendor + " " + e.Description)
		cat, conf, reason := "", "low", "Nothing in the vendor or description says what this was."
		for _, c := range existing {
			if strings.Contains(text, strings.ToLower(c)) {
				cat, conf, reason = c, "high", "The description mentions "+c+"."
			}
		}
		if cat == "" {
			for _, w := range fixtureCategoryWords {
				if regexp.MustCompile(w.words).MatchString(text) {
					cat, conf, reason = w.category, "medium", "The vendor or description looks like "+strings.ToLower(w.category)+"."
					break
				}
			}
		}
		isNew := cat != ""
		for _, c := range existing {
			if strings.EqualFold(c, cat) {
				cat, isNew = c, false
			}
		}
		out.Suggestions = append(out.Suggestions, struct {
			Ref        string `json:"ref" doc:"The expense's ref, e.g. E1"`
			Category   string `json:"category" doc:"An existing category exactly as listed, a short new one, or empty"`
			IsNew      bool   `json:"isNew" doc:"True only for a category that isn't in the owner's list"`
			Confidence string `json:"confidence" enum:"low,medium,high"`
			Reason     string `json:"reason"`
		}{e.Ref, cat, isNew, conf, reason})
	}
	return out
}
