package work

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"invoice-studio/api/internal/db/dbq"
	"invoice-studio/api/internal/money"
)

// Billing terms on contracts and projects: payment terms in days, billing
// frequency, dates and (on contracts) the agreed rate. Terms are typed by the
// owner or applied from a contract read with AI (ApplyContractTerms); either
// way only values the owner confirmed are saved.

var billingFrequencies = map[string]bool{"": true, "weekly": true, "biweekly": true, "monthly": true, "quarterly": true, "milestone": true, "one_off": true}

var rateUnits = map[string]bool{"": true, "hour": true, "day": true, "week": true, "month": true, "project": true, "item": true}

type termFields struct {
	paymentTerms *int32
	frequency    string
	start, end   *time.Time
}

func checkTerms(fe *fieldErrors, paymentTerms *int, frequency, start, end string) termFields {
	var t termFields
	if paymentTerms != nil {
		if *paymentTerms < 0 || *paymentTerms > 365 {
			fe.add("body.paymentTerms", "must be between 0 and 365 days")
		} else {
			n := int32(*paymentTerms)
			t.paymentTerms = &n
		}
	}
	t.frequency = strings.ToLower(strings.TrimSpace(frequency))
	if !billingFrequencies[t.frequency] {
		fe.add("body.billingFrequency", "must be weekly, biweekly, monthly, quarterly, milestone or one_off")
	}
	t.start = parseOptionalDate(fe, "body.startDate", start)
	t.end = parseOptionalDate(fe, "body.endDate", end)
	if t.start != nil && t.end != nil && t.end.Before(*t.start) {
		fe.add("body.endDate", "the end date can't be before the start date")
	}
	return t
}

type contractRate struct {
	rate     *decimal.Decimal
	unit     string
	currency *string
}

func checkContractRate(fe *fieldErrors, rate, unit, currency string) contractRate {
	var r contractRate
	if strings.TrimSpace(rate) != "" {
		if v, ok := parseDecimal(fe, "body.rate", rate, 4); ok {
			r.rate = &v
		}
	}
	r.unit = strings.ToLower(strings.TrimSpace(unit))
	if !rateUnits[r.unit] {
		fe.add("body.rateUnit", "must be hour, day, week, month, project or item")
	}
	if c := strings.ToUpper(strings.TrimSpace(currency)); c != "" {
		if _, err := money.Lookup(c); err != nil {
			fe.add("body.currency", "%s is not a supported currency", c)
		} else {
			r.currency = &c
		}
	}
	return r
}

// AIAppliedTerm is one term the owner confirmed, with the passage of the
// contract it came from (kept in the audit log).
type AIAppliedTerm struct {
	Field   string `json:"field" doc:"Contract: rate, rateUnit, currency, paymentTerms, billingFrequency, startDate, endDate, notes. Project: hourlyRate, currency, paymentTerms, billingFrequency, startDate, endDate, notes."`
	Value   string `json:"value" maxLength:"4000" doc:"The confirmed value. Notes are added to the existing notes, never replace them."`
	Excerpt string `json:"excerpt,omitempty" maxLength:"2000" doc:"The words in the contract this value came from"`
}

// AIApplyTermsProject says which project receives terms.
type AIApplyTermsProject struct {
	ProjectID string          `json:"projectId,omitempty" format:"uuid" doc:"Update this project (it must belong to the contract's client). Leave out to create a project."`
	Name      string          `json:"name,omitempty" maxLength:"200" doc:"Name of the new project, when projectId is left out"`
	Terms     []AIAppliedTerm `json:"terms,omitempty" maxItems:"20"`
}

// AIApplyTermsInput is what the owner chose to apply from a contract's terms.
type AIApplyTermsInput struct {
	Contract []AIAppliedTerm      `json:"contract,omitempty" maxItems:"20" doc:"Terms to save on the contract"`
	Project  *AIApplyTermsProject `json:"project,omitempty" doc:"Terms to save on a project; leave out to change no project"`
	Source   string               `json:"source,omitempty" enum:"ai,manual" doc:"Where the values came from, for the audit log; defaults to ai"`
}

// AIApplyTermsResult is the contract and project after applying.
type AIApplyTermsResult struct {
	Contract Contract `json:"contract"`
	Project  *Project `json:"project,omitempty"`
	Applied  int      `json:"applied" doc:"How many fields were saved (each is in the audit log with its excerpt)"`
}

var contractTermFields = map[string]bool{"rate": true, "rateUnit": true, "currency": true, "paymentTerms": true, "billingFrequency": true, "startDate": true, "endDate": true, "notes": true}
var projectTermFields = map[string]bool{"hourlyRate": true, "currency": true, "paymentTerms": true, "billingFrequency": true, "startDate": true, "endDate": true, "notes": true}

// termChange is one applied field for the audit log.
type termChange struct {
	entity  string
	id      uuid.UUID
	field   string
	from    string
	to      string
	excerpt string
}

// ApplyContractTerms saves the terms the owner confirmed onto a contract and,
// optionally, onto a new or existing project of the same client. Everything
// happens in one transaction; each changed field is written to audit_log with
// the excerpt it came from. Values are validated like the normal forms; nothing
// is inferred or filled in that the input doesn't name.
func (s *Service) ApplyContractTerms(ctx context.Context, contractID uuid.UUID, in AIApplyTermsInput) (AIApplyTermsResult, error) {
	source := in.Source
	if source == "" {
		source = "ai"
	}
	if source != "ai" && source != "manual" {
		return AIApplyTermsResult{}, &ValidationError{Message: "the request has problems", Fields: []FieldError{{"body.source", "must be ai or manual"}}}
	}
	if len(in.Contract) == 0 && (in.Project == nil || (len(in.Project.Terms) == 0 && in.Project.ProjectID != "")) {
		return AIApplyTermsResult{}, &ValidationError{Message: "choose at least one term to apply"}
	}
	var projectID *uuid.UUID
	applied := 0
	err := s.tx(ctx, func(_ pgx.Tx, q *dbq.Queries) error {
		c, err := q.AIContractLock(ctx, contractID)
		if err != nil {
			return notFound("contract", err)
		}
		if c.ArchivedAt != nil {
			return conflict("this contract is archived; restore it before applying terms")
		}
		var fe fieldErrors
		var changes []termChange

		// ── contract ──
		next := c
		seen := map[string]bool{}
		for i, t := range in.Contract {
			loc := fmt.Sprintf("body.contract[%d]", i)
			if !contractTermFields[t.Field] {
				fe.add(loc+".field", "a contract has no term %q", t.Field)
				continue
			}
			if seen[t.Field] {
				fe.add(loc+".field", "%s is listed twice", t.Field)
				continue
			}
			seen[t.Field] = true
			from, to, ok := applyContractField(&fe, loc+".value", &next, t)
			if ok && from != to {
				changes = append(changes, termChange{"contract", c.ID, t.Field, from, to, t.Excerpt})
			}
		}
		if next.StartDate != nil && next.EndDate != nil && next.EndDate.Before(*next.StartDate) {
			fe.add("body.contract", "the end date can't be before the start date")
		}

		// ── project ──
		var proj *dbq.Project
		creating := false
		if in.Project != nil {
			if pid := strings.TrimSpace(in.Project.ProjectID); pid != "" {
				id, err := uuid.Parse(pid)
				if err != nil {
					fe.add("body.project.projectId", "must be a valid id")
				} else {
					p, err := q.ProjectGetForUpdate(ctx, id)
					switch {
					case errors.Is(err, pgx.ErrNoRows):
						fe.add("body.project.projectId", "no project has this id")
					case err != nil:
						return err
					case p.ClientID != c.ClientID:
						fe.add("body.project.projectId", "this project is for another client; pick one of the contract's client's projects")
					default:
						proj = &p
					}
				}
			} else {
				creating = true
				name := strings.TrimSpace(in.Project.Name)
				if name == "" {
					fe.add("body.project.name", "give the new project a name")
				}
				client, err := q.WorkGetClient(ctx, c.ClientID)
				if err != nil {
					return err
				}
				if client.ArchivedAt != nil {
					fe.add("body.project", "the contract's client is archived; restore it before adding a project")
				}
				cur := "USD"
				switch {
				case next.Currency != nil:
					cur = *next.Currency
				case client.DefaultCurrency != nil:
					cur = *client.DefaultCurrency
				}
				proj = &dbq.Project{ClientID: c.ClientID, Name: name, Status: "active", Currency: cur}
			}
			if proj != nil {
				seen := map[string]bool{}
				for i, t := range in.Project.Terms {
					loc := fmt.Sprintf("body.project.terms[%d]", i)
					if !projectTermFields[t.Field] {
						fe.add(loc+".field", "a project has no term %q", t.Field)
						continue
					}
					if seen[t.Field] {
						fe.add(loc+".field", "%s is listed twice", t.Field)
						continue
					}
					seen[t.Field] = true
					from, to, ok := applyProjectField(&fe, loc+".value", proj, t)
					if ok && (from != to || creating) {
						changes = append(changes, termChange{"project", proj.ID, t.Field, from, to, t.Excerpt})
					}
				}
				if proj.StartDate != nil && proj.EndDate != nil && proj.EndDate.Before(*proj.StartDate) {
					fe.add("body.project", "the project's end date can't be before its start date")
				}
			}
		}
		if err := fe.err("some terms can't be applied"); err != nil {
			return err
		}

		// ── save ──
		if creating {
			p, err := q.ProjectCreate(ctx, dbq.ProjectCreateParams{
				ClientID: proj.ClientID, Name: proj.Name, Status: proj.Status, Currency: proj.Currency,
				HourlyRate: proj.HourlyRate, Budget: proj.Budget, Notes: proj.Notes,
				PaymentTerms: proj.PaymentTerms, BillingFrequency: proj.BillingFrequency, StartDate: proj.StartDate, EndDate: proj.EndDate,
			})
			if err != nil {
				return err
			}
			proj.ID = p.ID
			for i := range changes {
				if changes[i].entity == "project" {
					changes[i].id = p.ID
				}
			}
			if err := audit(ctx, q, "project.created", "project", p.ID, map[string]any{"name": p.Name, "fromContract": c.ID.String(), "source": source}); err != nil {
				return err
			}
		} else if proj != nil {
			if _, err := q.ProjectUpdate(ctx, dbq.ProjectUpdateParams{
				ID: proj.ID, ClientID: proj.ClientID, Name: proj.Name, Status: proj.Status, Currency: proj.Currency,
				HourlyRate: proj.HourlyRate, Budget: proj.Budget, Notes: proj.Notes,
				PaymentTerms: proj.PaymentTerms, BillingFrequency: proj.BillingFrequency, StartDate: proj.StartDate, EndDate: proj.EndDate,
			}); err != nil {
				return err
			}
		}
		if proj != nil {
			projectID = &proj.ID
			// A contract without a project is linked to the one that got its terms.
			if next.ProjectID == nil {
				next.ProjectID = &proj.ID
				changes = append(changes, termChange{"contract", c.ID, "projectId", "", proj.ID.String(), ""})
			}
		}
		if _, err := q.ContractUpdate(ctx, dbq.ContractUpdateParams{
			ID: c.ID, ClientID: next.ClientID, ProjectID: next.ProjectID, Title: next.Title, StartDate: next.StartDate, EndDate: next.EndDate,
			Notes: next.Notes, Rate: next.Rate, RateUnit: next.RateUnit, Currency: next.Currency,
			PaymentTerms: next.PaymentTerms, BillingFrequency: next.BillingFrequency,
		}); err != nil {
			return err
		}
		for _, ch := range changes {
			data := map[string]any{"field": ch.field, "from": ch.from, "to": ch.to, "excerpt": ch.excerpt, "source": source}
			if ch.entity == "project" {
				data["contractId"] = c.ID.String()
			}
			if err := audit(ctx, q, ch.entity+".term_applied", ch.entity, ch.id, data); err != nil {
				return err
			}
		}
		applied = len(changes)
		return nil
	})
	if err != nil {
		return AIApplyTermsResult{}, err
	}
	out := AIApplyTermsResult{Applied: applied}
	if out.Contract, err = s.GetContract(ctx, contractID); err != nil {
		return out, err
	}
	if projectID != nil {
		p, err := s.GetProject(ctx, *projectID)
		if err != nil {
			return out, err
		}
		out.Project = &p
	}
	return out, nil
}

func applyContractField(fe *fieldErrors, loc string, c *dbq.Contract, t AIAppliedTerm) (from, to string, ok bool) {
	v := strings.TrimSpace(t.Value)
	switch t.Field {
	case "rate":
		from = decString(c.Rate)
		r, ok := parseTermDecimal(fe, loc, v)
		if !ok {
			return from, "", false
		}
		c.Rate = r
		return from, decString(c.Rate), true
	case "rateUnit":
		from = c.RateUnit
		u := strings.ToLower(v)
		if !rateUnits[u] {
			fe.add(loc, "must be hour, day, week, month, project or item")
			return from, "", false
		}
		c.RateUnit = u
		return from, u, true
	case "currency":
		from = strOr(c.Currency)
		cur, ok := parseTermCurrency(fe, loc, v)
		if !ok {
			return from, "", false
		}
		c.Currency = cur
		return from, strOr(cur), true
	case "paymentTerms":
		from = int32String(c.PaymentTerms)
		n, ok := parseTermDays(fe, loc, v)
		if !ok {
			return from, "", false
		}
		c.PaymentTerms = n
		return from, int32String(n), true
	case "billingFrequency":
		from = c.BillingFrequency
		f := strings.ToLower(v)
		if !billingFrequencies[f] {
			fe.add(loc, "must be weekly, biweekly, monthly, quarterly, milestone or one_off")
			return from, "", false
		}
		c.BillingFrequency = f
		return from, f, true
	case "startDate", "endDate":
		target := &c.StartDate
		if t.Field == "endDate" {
			target = &c.EndDate
		}
		from = deref(dateString(*target))
		d := parseOptionalDate(fe, loc, v)
		if v != "" && d == nil {
			return from, "", false
		}
		*target = d
		return from, deref(dateString(d)), true
	case "notes":
		from = c.Notes
		c.Notes = appendNote(c.Notes, v)
		return from, c.Notes, true
	}
	return "", "", false
}

func applyProjectField(fe *fieldErrors, loc string, p *dbq.Project, t AIAppliedTerm) (from, to string, ok bool) {
	v := strings.TrimSpace(t.Value)
	switch t.Field {
	case "hourlyRate":
		from = decString(p.HourlyRate)
		r, ok := parseTermDecimal(fe, loc, v)
		if !ok {
			return from, "", false
		}
		p.HourlyRate = r
		return from, decString(r), true
	case "currency":
		from = p.Currency
		cur, ok := parseTermCurrency(fe, loc, v)
		if !ok {
			return from, "", false
		}
		if cur == nil {
			fe.add(loc, "a project needs a currency")
			return from, "", false
		}
		p.Currency = *cur
		return from, *cur, true
	case "paymentTerms":
		from = int32String(p.PaymentTerms)
		n, ok := parseTermDays(fe, loc, v)
		if !ok {
			return from, "", false
		}
		p.PaymentTerms = n
		return from, int32String(n), true
	case "billingFrequency":
		from = p.BillingFrequency
		f := strings.ToLower(v)
		if !billingFrequencies[f] {
			fe.add(loc, "must be weekly, biweekly, monthly, quarterly, milestone or one_off")
			return from, "", false
		}
		p.BillingFrequency = f
		return from, f, true
	case "startDate", "endDate":
		target := &p.StartDate
		if t.Field == "endDate" {
			target = &p.EndDate
		}
		from = deref(dateString(*target))
		d := parseOptionalDate(fe, loc, v)
		if v != "" && d == nil {
			return from, "", false
		}
		*target = d
		return from, deref(dateString(d)), true
	case "notes":
		from = p.Notes
		p.Notes = appendNote(p.Notes, v)
		return from, p.Notes, true
	}
	return "", "", false
}

func parseTermDecimal(fe *fieldErrors, loc, v string) (*decimal.Decimal, bool) {
	if v == "" {
		return nil, true
	}
	d, ok := parseDecimal(fe, loc, v, 4)
	if !ok {
		return nil, false
	}
	return &d, true
}

func parseTermCurrency(fe *fieldErrors, loc, v string) (*string, bool) {
	c := strings.ToUpper(v)
	if c == "" {
		return nil, true
	}
	if _, err := money.Lookup(c); err != nil {
		fe.add(loc, "%s is not a supported currency", c)
		return nil, false
	}
	return &c, true
}

func parseTermDays(fe *fieldErrors, loc, v string) (*int32, bool) {
	if v == "" {
		return nil, true
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 || n > 365 {
		fe.add(loc, "payment terms must be a whole number of days from 0 to 365")
		return nil, false
	}
	x := int32(n)
	return &x, true
}

// appendNote adds a line to existing notes, never replacing them.
func appendNote(notes, add string) string {
	add = strings.TrimSpace(add)
	switch {
	case add == "":
		return notes
	case strings.Contains(notes, add):
		return notes
	case strings.TrimSpace(notes) == "":
		return add
	}
	out := strings.TrimRight(notes, "\n") + "\n" + add
	if len([]rune(out)) > 4000 {
		return notes
	}
	return out
}

func decString(d *decimal.Decimal) string {
	if d == nil {
		return ""
	}
	return d.String()
}

func int32String(n *int32) string {
	if n == nil {
		return ""
	}
	return strconv.Itoa(int(*n))
}

func strOr(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
