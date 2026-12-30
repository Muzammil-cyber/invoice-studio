package work

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"invoice-studio/api/internal/db/dbq"
	"invoice-studio/api/internal/invoicing"
)

const printDate = "2 Jan 2006"

// WorkBillInput says which unbilled work goes onto a new invoice draft.
type WorkBillInput struct {
	ProjectID         string   `json:"projectId,omitempty" format:"uuid" doc:"Bill this project's work"`
	ClientID          string   `json:"clientId,omitempty" format:"uuid" doc:"Bill all of this client's projects (when no project is given)"`
	WorkLogIDs        []string `json:"workLogIds,omitempty" maxItems:"1000" doc:"Only these entries; all must be billable and unbilled"`
	To                string   `json:"to,omitempty" format:"date" doc:"Only work logged on or before this date"`
	Currency          string   `json:"currency,omitempty" maxLength:"3" doc:"Needed only when the work is in more than one currency"`
	GroupBy           string   `json:"groupBy,omitempty" enum:"project,entry" doc:"project (default): one line per project, unit and rate; entry: one line per entry"`
	BusinessProfileID string   `json:"businessProfileId,omitempty" format:"uuid" doc:"Defaults to the default business profile"`
}

// WorkBillResult is the invoice draft the work went onto.
type WorkBillResult struct {
	Invoice    invoicing.Invoice `json:"invoice"`
	WorkLogIDs []string          `json:"workLogIds" doc:"The entries now billed to the invoice"`
}

type billLog struct {
	id          uuid.UUID
	projectID   uuid.UUID
	projectName string
	clientID    uuid.UUID
	date        time.Time
	quantity    decimal.Decimal
	unit, desc  string
	rate        decimal.Decimal
	currency    string
}

// BillWork puts billable, unbilled work on a new invoice draft (created
// through internal/invoicing) and links each entry to it, in one transaction.
// The entries are locked first, so the same work can never be billed twice.
func (s *Service) BillWork(ctx context.Context, in WorkBillInput) (WorkBillResult, error) {
	var fe fieldErrors
	projectID := parseOptionalID(&fe, "body.projectId", in.ProjectID)
	clientID := parseOptionalID(&fe, "body.clientId", in.ClientID)
	to := parseOptionalDate(&fe, "body.to", in.To)
	ids := make([]uuid.UUID, 0, len(in.WorkLogIDs))
	for i, raw := range in.WorkLogIDs {
		id, err := uuid.Parse(raw)
		if err != nil {
			fe.add(fmt.Sprintf("body.workLogIds[%d]", i), "must be a valid id")
			continue
		}
		ids = append(ids, id)
	}
	if projectID == nil && clientID == nil && len(ids) == 0 {
		fe.add("body.projectId", "choose a project or a client to bill")
	}
	groupBy := in.GroupBy
	if groupBy == "" {
		groupBy = "project"
	}
	if groupBy != "project" && groupBy != "entry" {
		fe.add("body.groupBy", "must be project or entry")
	}
	if err := fe.err("the billing request has problems"); err != nil {
		return WorkBillResult{}, err
	}

	var invoiceID uuid.UUID
	var billed []string
	err := s.tx(ctx, func(tx pgx.Tx, q *dbq.Queries) error {
		if projectID != nil {
			p, err := q.ProjectGet(ctx, *projectID)
			if err != nil {
				return notFound("project", err)
			}
			if clientID != nil && *clientID != p.ClientID {
				return &ValidationError{Message: "the billing request has problems", Fields: []FieldError{{Location: "body.clientId", Message: "this project belongs to another client"}}}
			}
		}
		rows, err := q.WorkLogLockUnbilled(ctx, dbq.WorkLogLockUnbilledParams{ProjectID: projectID, ClientID: clientID, DateTo: to, Ids: ids})
		if err != nil {
			return err
		}
		if len(ids) > 0 && len(rows) != len(uniqueIDs(ids)) {
			return conflict("some of the chosen work is already billed, not billable or removed; reload the list and try again")
		}
		if len(rows) == 0 {
			return conflict("there is no unbilled billable work to bill here")
		}
		logs := make([]billLog, 0, len(rows))
		currencies := map[string]bool{}
		clients := map[uuid.UUID]bool{}
		for _, r := range rows {
			logs = append(logs, billLog{
				id: r.ID, projectID: r.ProjectID, projectName: r.ProjectName, clientID: r.ClientID, date: r.WorkDate,
				quantity: r.Quantity, unit: r.Unit, desc: r.Description, rate: r.Rate, currency: r.Currency,
			})
			currencies[r.Currency] = true
			clients[r.ClientID] = true
		}
		if len(clients) > 1 {
			return &ValidationError{Message: "the chosen work is for more than one client; bill one client at a time"}
		}
		cur := strings.ToUpper(strings.TrimSpace(in.Currency))
		if cur != "" {
			kept := logs[:0]
			for _, l := range logs {
				if l.currency == cur {
					kept = append(kept, l)
				}
			}
			logs = kept
			if len(logs) == 0 {
				return conflict("there is no unbilled work in %s here", cur)
			}
		} else if len(currencies) > 1 {
			return &ValidationError{Message: "the work is in more than one currency", Fields: []FieldError{{
				Location: "body.currency", Message: "the work is in " + joinKeys(currencies) + "; choose one currency to bill at a time",
			}}}
		} else {
			cur = logs[0].currency
		}

		lines := workLines(logs, groupBy)
		projects := make([]uuid.UUID, len(logs))
		for i, l := range logs {
			projects[i] = l.projectID
		}
		issue, due, err := s.projectTermsDates(ctx, q, projects)
		if err != nil {
			return err
		}
		invoiceID, err = s.invoices.CreateDraftTx(ctx, tx, invoicing.InvoiceDraftInput{
			BusinessProfileID: in.BusinessProfileID, ClientID: logs[0].clientID.String(), Currency: cur, Lines: lines,
			IssueDate: issue, DueDate: due,
		})
		if err != nil {
			return err
		}
		logIDs := make([]uuid.UUID, len(logs))
		for i, l := range logs {
			logIDs[i] = l.id
			billed = append(billed, l.id.String())
		}
		n, err := q.WorkLogMarkBilled(ctx, dbq.WorkLogMarkBilledParams{InvoiceID: &invoiceID, Ids: logIDs})
		if err != nil {
			return err
		}
		if n != int64(len(logIDs)) {
			return conflict("some of the work was billed by another request; reload the list and try again")
		}
		return audit(ctx, q, "work_log.billed", "invoice", invoiceID, map[string]any{"workLogIds": billed})
	})
	if err != nil {
		return WorkBillResult{}, err
	}
	inv, err := s.invoices.Get(ctx, invoiceID)
	if err != nil {
		return WorkBillResult{}, err
	}
	return WorkBillResult{Invoice: inv, WorkLogIDs: billed}, nil
}

// BillProjectTx puts a project's unbilled, billable work dated up to upTo on a
// new draft inside tx, using draft for everything but the lines. It reports
// false, and creates nothing, when there is no such work. Only work in the
// draft's currency is billed.
func BillProjectTx(ctx context.Context, tx pgx.Tx, invoices *invoicing.Service, projectID uuid.UUID, upTo time.Time, draft invoicing.InvoiceDraftInput, auditData map[string]any) (uuid.UUID, bool, error) {
	q := dbq.New(tx)
	rows, err := q.WorkLogLockUnbilled(ctx, dbq.WorkLogLockUnbilledParams{ProjectID: &projectID, DateTo: &upTo, Ids: []uuid.UUID{}})
	if err != nil {
		return uuid.Nil, false, err
	}
	var logs []billLog
	var ids []uuid.UUID
	for _, r := range rows {
		if r.Currency != draft.Currency {
			continue
		}
		logs = append(logs, billLog{
			id: r.ID, projectID: r.ProjectID, projectName: r.ProjectName, date: r.WorkDate,
			quantity: r.Quantity, unit: r.Unit, desc: r.Description, rate: r.Rate, currency: r.Currency,
		})
		ids = append(ids, r.ID)
	}
	if len(logs) == 0 {
		return uuid.Nil, false, nil
	}
	draft.Lines = workLines(logs, "project")
	invoiceID, err := invoices.CreateDraftFromTx(ctx, tx, draft, auditData)
	if err != nil {
		return uuid.Nil, false, err
	}
	n, err := q.WorkLogMarkBilled(ctx, dbq.WorkLogMarkBilledParams{InvoiceID: &invoiceID, Ids: ids})
	if err != nil {
		return uuid.Nil, false, err
	}
	if n != int64(len(ids)) {
		return uuid.Nil, false, conflict("some of the work was billed by another request; try again")
	}
	return invoiceID, true, audit(ctx, q, "work_log.billed", "invoice", invoiceID, map[string]any{"workLogIds": ids})
}

func uniqueIDs(ids []uuid.UUID) map[uuid.UUID]bool {
	m := make(map[uuid.UUID]bool, len(ids))
	for _, id := range ids {
		m[id] = true
	}
	return m
}

func joinKeys(m map[string]bool) string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return strings.Join(keys, " and ")
}

// workLines turns work logs (already sorted by project and date) into invoice
// lines. Grouped lines sum the quantity per project, unit and rate; the
// invoice then calculates round(quantity × rate) like any other line.
func workLines(logs []billLog, groupBy string) []invoicing.InvoiceLineInput {
	if groupBy == "entry" {
		out := make([]invoicing.InvoiceLineInput, 0, len(logs))
		for _, l := range logs {
			desc := l.desc
			details := l.date.Format(printDate)
			if desc == "" {
				desc = l.projectName
			} else {
				details = l.projectName + " · " + details
			}
			out = append(out, invoicing.InvoiceLineInput{
				Description: truncate(desc, 500), Details: details, Quantity: l.quantity.String(), Unit: l.unit, UnitPrice: l.rate.String(),
				Source: workLogSource(l.id),
			})
		}
		return out
	}
	type key struct {
		project uuid.UUID
		unit    string
		rate    string
	}
	type group struct {
		name        string
		unit        string
		rate        decimal.Decimal
		qty         decimal.Decimal
		first, last time.Time
		entries     int
	}
	groups := map[key]*group{}
	var order []key
	for _, l := range logs {
		k := key{l.projectID, l.unit, l.rate.String()}
		g := groups[k]
		if g == nil {
			g = &group{name: l.projectName, unit: l.unit, rate: l.rate, first: l.date, last: l.date}
			groups[k] = g
			order = append(order, k)
		}
		g.qty = g.qty.Add(l.quantity)
		g.entries++
		if l.date.Before(g.first) {
			g.first = l.date
		}
		if l.date.After(g.last) {
			g.last = l.date
		}
	}
	out := make([]invoicing.InvoiceLineInput, 0, len(order))
	for _, k := range order {
		g := groups[k]
		period := g.first.Format(printDate)
		if !g.last.Equal(g.first) {
			period += " – " + g.last.Format(printDate)
		}
		entries := "1 entry"
		if g.entries != 1 {
			entries = fmt.Sprintf("%d entries", g.entries)
		}
		out = append(out, invoicing.InvoiceLineInput{
			Description: truncate(g.name, 500), Details: entries + ", " + period, Quantity: g.qty.String(), Unit: g.unit, UnitPrice: g.rate.String(),
			Source: workGroupSource(k.project, g.unit, g.rate),
		})
	}
	return out
}

// Line sources (invoice_line_items.source): where a draft line came from, so
// unbilling can remove or recalculate it.
func workLogSource(id uuid.UUID) string { return "work_log:" + id.String() }

func workGroupSource(project uuid.UUID, unit string, rate decimal.Decimal) string {
	return "work_group:" + project.String() + ":" + unit + ":" + rate.String()
}

func expenseSource(id uuid.UUID) string { return "expense:" + id.String() }

func truncate(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// UnbillInput is the optional body of an unbill request.
type UnbillInput struct {
	RemoveLine *bool `json:"removeLine,omitempty" doc:"Also remove (or, for a grouped line, recalculate) the line it produced on the draft. Default true. Ignored when the invoice is void"`
}

func (in UnbillInput) removeLine() bool { return in.RemoveLine == nil || *in.RemoveLine }

// UnbillLineResult says what happened to the draft line when unbilling.
type UnbillLineResult string

const (
	UnbillLineRemoved  UnbillLineResult = "removed"   // the line (or charge) is gone from the draft
	UnbillLineUpdated  UnbillLineResult = "updated"   // a grouped line was recalculated without this entry
	UnbillLineKept     UnbillLineResult = "kept"      // removeLine was false, or the invoice is void
	UnbillLineNotFound UnbillLineResult = "not_found" // no line on the draft came from it (edited or typed by hand)
)

// WorkLogUnbillResult is the unbilled entry and what happened to its line.
type WorkLogUnbillResult struct {
	WorkLog   WorkLog `json:"workLog"`
	Line      string  `json:"line" enum:"removed,updated,kept,not_found" doc:"What happened to the draft line the entry produced"`
	InvoiceID string  `json:"invoiceId" format:"uuid"`
}

// UnbillWorkLog takes an entry off its invoice so it can be billed again. Only
// allowed while that invoice is a draft or void; work on an issued invoice
// stays billed. (Deleting a draft unbills its work automatically.) With
// removeLine (the default) its line is removed from the draft in the same
// transaction; a line grouping several entries is recalculated from the
// entries still billed to it, or removed when none are left.
func (s *Service) UnbillWorkLog(ctx context.Context, id uuid.UUID, in UnbillInput) (WorkLogUnbillResult, error) {
	var res WorkLogUnbillResult
	line := UnbillLineKept
	err := s.tx(ctx, func(tx pgx.Tx, q *dbq.Queries) error {
		w, err := q.WorkLogGetForUpdate(ctx, id)
		if err != nil || w.ArchivedAt != nil {
			return notFound("work log", orNoRows(err))
		}
		if w.InvoiceID == nil {
			return conflict("this work isn't billed")
		}
		invoiceID := *w.InvoiceID
		res.InvoiceID = invoiceID.String()
		inv, err := checkUnbillable(ctx, q, invoiceID)
		if err != nil {
			return err
		}
		if _, err := q.WorkLogUnbill(ctx, id); err != nil {
			return err
		}
		if in.removeLine() && inv.Status == "draft" {
			if line, err = s.removeWorkLogLine(ctx, tx, q, w, invoiceID); err != nil {
				return err
			}
		}
		return audit(ctx, q, "work_log.unbilled", "work_log", id, map[string]any{"invoiceId": invoiceID.String(), "line": string(line)})
	})
	if err != nil {
		return res, err
	}
	res.Line = string(line)
	res.WorkLog, err = s.GetWorkLog(ctx, id)
	return res, err
}

// removeWorkLogLine removes the entry's own line, or recalculates the grouped
// line it was part of from the entries still billed to the draft.
func (s *Service) removeWorkLogLine(ctx context.Context, tx pgx.Tx, q *dbq.Queries, w dbq.WorkLog, invoiceID uuid.UUID) (UnbillLineResult, error) {
	r, err := s.invoices.EditSourceLinesTx(ctx, tx, invoiceID, workLogSource(w.ID), func(invoicing.InvoiceLineInput) *invoicing.InvoiceLineInput { return nil })
	if err != nil || r.Changed() {
		return UnbillLineRemoved, err
	}
	rest, err := q.WorkLogBilledInGroup(ctx, dbq.WorkLogBilledInGroupParams{
		InvoiceID: &invoiceID, ProjectID: w.ProjectID, Unit: w.Unit, Rate: w.Rate, ExcludeID: w.ID,
	})
	if err != nil {
		return "", err
	}
	logs := make([]billLog, 0, len(rest))
	for _, l := range rest {
		logs = append(logs, billLog{
			id: l.ID, projectID: l.ProjectID, projectName: l.ProjectName, date: l.WorkDate,
			quantity: l.Quantity, unit: l.Unit, desc: l.Description, rate: l.Rate, currency: l.Currency,
		})
	}
	var regrouped *invoicing.InvoiceLineInput
	if lines := workLines(logs, "project"); len(lines) == 1 {
		regrouped = &lines[0]
	}
	r, err = s.invoices.EditSourceLinesTx(ctx, tx, invoiceID, workGroupSource(w.ProjectID, w.Unit, w.Rate), func(cur invoicing.InvoiceLineInput) *invoicing.InvoiceLineInput {
		if regrouped == nil {
			return nil // no entries left in the group
		}
		// Keep what the owner may have edited (description, price); only the
		// quantity and the entries/period summary follow the remaining work.
		cur.Quantity, cur.Details = regrouped.Quantity, regrouped.Details
		return &cur
	})
	switch {
	case err != nil:
		return "", err
	case r.LinesRemoved > 0:
		return UnbillLineRemoved, nil
	case r.LinesUpdated > 0:
		return UnbillLineUpdated, nil
	default:
		return UnbillLineNotFound, nil
	}
}

func checkUnbillable(ctx context.Context, q *dbq.Queries, invoiceID uuid.UUID) (dbq.WorkGetInvoiceRow, error) {
	inv, err := q.WorkGetInvoice(ctx, invoiceID)
	if err != nil {
		return inv, err
	}
	if inv.Status == "issued" {
		return inv, conflict("invoice %s is issued, so this stays billed; void the invoice first if it was a mistake", deref(inv.Number))
	}
	return inv, nil
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// ExpenseBillInput says which billable expenses go onto which invoice draft.
type ExpenseBillInput struct {
	ExpenseIDs        []string `json:"expenseIds" minItems:"1" maxItems:"200"`
	InvoiceID         string   `json:"invoiceId,omitempty" format:"uuid" doc:"An existing draft to add them to; leave out to create a new draft"`
	BusinessProfileID string   `json:"businessProfileId,omitempty" format:"uuid" doc:"For a new draft; defaults to the default business profile"`
	As                string   `json:"as,omitempty" enum:"line,charge" doc:"line (default): a line item, taxed like other lines; charge: an untaxed charge"`
}

// ExpenseBillResult is the invoice draft the expenses went onto.
type ExpenseBillResult struct {
	Invoice    invoicing.Invoice `json:"invoice"`
	ExpenseIDs []string          `json:"expenseIds"`
}

// BillExpenses adds billable, unbilled expenses to an invoice draft as lines
// or charges (through internal/invoicing) and marks them billed, in one
// transaction. All must be for the invoice's client and in its currency.
func (s *Service) BillExpenses(ctx context.Context, in ExpenseBillInput) (ExpenseBillResult, error) {
	var fe fieldErrors
	ids := make([]uuid.UUID, 0, len(in.ExpenseIDs))
	for i, raw := range in.ExpenseIDs {
		id, err := uuid.Parse(raw)
		if err != nil {
			fe.add(fmt.Sprintf("body.expenseIds[%d]", i), "must be a valid id")
			continue
		}
		ids = append(ids, id)
	}
	if len(in.ExpenseIDs) == 0 {
		fe.add("body.expenseIds", "choose at least one expense")
	}
	target := parseOptionalID(&fe, "body.invoiceId", in.InvoiceID)
	as := in.As
	if as == "" {
		as = "line"
	}
	if as != "line" && as != "charge" {
		fe.add("body.as", "must be line or charge")
	}
	if err := fe.err("the billing request has problems"); err != nil {
		return ExpenseBillResult{}, err
	}
	if len(uniqueIDs(ids)) != len(ids) {
		return ExpenseBillResult{}, &ValidationError{Message: "the same expense is listed twice"}
	}

	var invoiceID uuid.UUID
	var billed []string
	err := s.tx(ctx, func(tx pgx.Tx, q *dbq.Queries) error {
		rows, err := q.ExpenseLockForBilling(ctx, ids)
		if err != nil {
			return err
		}
		if len(rows) != len(ids) {
			return &NotFoundError{What: "expense"}
		}
		var clientID *uuid.UUID
		currency := ""
		for _, e := range rows {
			label := expenseLabel(e.Vendor, e.Description)
			switch {
			case e.ArchivedAt != nil:
				return &NotFoundError{What: "expense"}
			case !e.Billable:
				return conflict("%q isn't billable; mark it billable first", label)
			case e.InvoiceID != nil:
				return conflict("%q is already on an invoice", label)
			}
			cid := e.ClientID
			if cid == nil {
				cid = e.ProjectClientID
			}
			if cid == nil {
				return conflict("%q has no client; choose its client first", label)
			}
			if clientID != nil && *clientID != *cid {
				return &ValidationError{Message: "the chosen expenses are for more than one client; bill one client at a time"}
			}
			clientID = cid
			if currency != "" && currency != e.Currency {
				return &ValidationError{Message: "the chosen expenses are in more than one currency; bill one currency at a time"}
			}
			currency = e.Currency
		}

		var lines []invoicing.InvoiceLineInput
		var charges []invoicing.InvoiceChargeInput
		for _, e := range rows {
			label := expenseLabel(e.Vendor, e.Description)
			if as == "charge" {
				charges = append(charges, invoicing.InvoiceChargeInput{Name: truncate(label, 100), Amount: e.Amount.String(), Source: expenseSource(e.ID)})
				continue
			}
			details := e.ExpenseDate.Format(printDate)
			if e.Category != "" {
				details = e.Category + " · " + details
			}
			lines = append(lines, invoicing.InvoiceLineInput{
				Description: truncate(label, 500), Details: details, Quantity: "1", UnitPrice: e.Amount.String(),
				Source: expenseSource(e.ID),
			})
		}

		if target != nil {
			inv, err := q.WorkGetInvoice(ctx, *target)
			if err != nil {
				return notFound("invoice", err)
			}
			if inv.ClientID != *clientID {
				return conflict("that invoice is for another client; choose one of this client's drafts or create a new draft")
			}
			if inv.Currency != currency {
				return conflict("that invoice is in %s but the expenses are in %s; choose a %s draft or create a new one", inv.Currency, currency, currency)
			}
			if err := s.invoices.AppendToDraftTx(ctx, tx, *target, lines, charges); err != nil {
				return err
			}
			invoiceID = *target
		} else {
			// A new draft needs at least one line; charges alone would print an empty invoice.
			if len(lines) == 0 {
				return &ValidationError{Message: "a new invoice needs at least one line", Fields: []FieldError{{
					Location: "body.as", Message: "add the expenses as lines, or choose an existing draft to add them to as charges",
				}}}
			}
			invoiceID, err = s.invoices.CreateDraftTx(ctx, tx, invoicing.InvoiceDraftInput{
				BusinessProfileID: in.BusinessProfileID, ClientID: clientID.String(), Currency: currency, Lines: lines, Charges: charges,
			})
			if err != nil {
				return err
			}
		}
		n, err := q.ExpenseMarkBilled(ctx, dbq.ExpenseMarkBilledParams{InvoiceID: &invoiceID, BilledAs: &as, Ids: ids})
		if err != nil {
			return err
		}
		if n != int64(len(ids)) {
			return conflict("some of these expenses were billed by another request; reload and try again")
		}
		for _, id := range ids {
			billed = append(billed, id.String())
		}
		return audit(ctx, q, "expense.billed", "invoice", invoiceID, map[string]any{"expenseIds": billed, "as": as})
	})
	if err != nil {
		return ExpenseBillResult{}, err
	}
	inv, err := s.invoices.Get(ctx, invoiceID)
	if err != nil {
		return ExpenseBillResult{}, err
	}
	return ExpenseBillResult{Invoice: inv, ExpenseIDs: billed}, nil
}

func expenseLabel(vendor, desc string) string {
	switch {
	case desc != "" && vendor != "":
		return vendor + " – " + desc
	case desc != "":
		return desc
	default:
		return vendor
	}
}

// ExpenseUnbillResult is the unbilled expense and what happened to its line.
type ExpenseUnbillResult struct {
	Expense   Expense `json:"expense"`
	Line      string  `json:"line" enum:"removed,updated,kept,not_found" doc:"What happened to the draft line or charge the expense produced"`
	InvoiceID string  `json:"invoiceId" format:"uuid"`
}

// UnbillExpense takes an expense off its invoice so it can be billed again.
// With removeLine (the default) the line or charge it produced is removed from
// the draft in the same transaction. Not allowed once the invoice is issued.
func (s *Service) UnbillExpense(ctx context.Context, id uuid.UUID, in UnbillInput) (ExpenseUnbillResult, error) {
	var res ExpenseUnbillResult
	line := UnbillLineKept
	err := s.tx(ctx, func(tx pgx.Tx, q *dbq.Queries) error {
		e, err := q.ExpenseGetForUpdate(ctx, id)
		if err != nil || e.ArchivedAt != nil {
			return notFound("expense", orNoRows(err))
		}
		if e.InvoiceID == nil {
			return conflict("this expense isn't billed")
		}
		invoiceID := *e.InvoiceID
		res.InvoiceID = invoiceID.String()
		inv, err := checkUnbillable(ctx, q, invoiceID)
		if err != nil {
			return err
		}
		if _, err := q.ExpenseUnbill(ctx, id); err != nil {
			return err
		}
		if in.removeLine() && inv.Status == "draft" {
			r, err := s.invoices.EditSourceLinesTx(ctx, tx, invoiceID, expenseSource(id), func(invoicing.InvoiceLineInput) *invoicing.InvoiceLineInput { return nil })
			if err != nil {
				return err
			}
			line = UnbillLineNotFound
			if r.Changed() {
				line = UnbillLineRemoved
			}
		}
		return audit(ctx, q, "expense.unbilled", "expense", id, map[string]any{"invoiceId": invoiceID.String(), "line": string(line)})
	})
	if err != nil {
		return res, err
	}
	res.Line = string(line)
	res.Expense, err = s.GetExpense(ctx, id)
	return res, err
}

// InvoiceSourceEstimate is the estimate an invoice was converted from.
type InvoiceSourceEstimate struct {
	ID     string `json:"id" format:"uuid"`
	Number string `json:"number"`
}

// InvoiceSources lists what an invoice was made from: the estimate it was
// converted from, and the work and expenses billed to it.
type InvoiceSources struct {
	Estimate *InvoiceSourceEstimate `json:"estimate,omitempty"`
	WorkLogs []WorkLog              `json:"workLogs"`
	Expenses []Expense              `json:"expenses"`
}

// InvoiceSources returns the work records linked to an invoice.
func (s *Service) InvoiceSources(ctx context.Context, invoiceID uuid.UUID) (InvoiceSources, error) {
	q := dbq.New(s.pool)
	if _, err := q.WorkGetInvoice(ctx, invoiceID); err != nil {
		return InvoiceSources{}, notFound("invoice", err)
	}
	out := InvoiceSources{WorkLogs: []WorkLog{}, Expenses: []Expense{}}
	est, err := q.EstimateByInvoice(ctx, &invoiceID)
	switch {
	case err == nil:
		out.Estimate = &InvoiceSourceEstimate{ID: est.ID.String(), Number: est.Number}
	case !errors.Is(err, pgx.ErrNoRows):
		return out, err
	}
	logs, err := s.ListWorkLogs(ctx, WorkLogListFilter{InvoiceID: invoiceID.String(), Limit: 200})
	if err != nil {
		return out, err
	}
	out.WorkLogs = logs.Items
	exps, err := s.ListExpenses(ctx, ExpenseListFilter{InvoiceID: invoiceID.String(), Limit: 200})
	if err != nil {
		return out, err
	}
	out.Expenses = exps.Items
	return out, nil
}

// projectTermsDates returns today and today plus the project's payment terms
// when all the billed items belong to one project that has payment terms;
// otherwise both are empty and the invoice uses the client's terms.
func (s *Service) projectTermsDates(ctx context.Context, q *dbq.Queries, projects []uuid.UUID) (string, string, error) {
	if len(projects) == 0 {
		return "", "", nil
	}
	for _, p := range projects[1:] {
		if p != projects[0] {
			return "", "", nil
		}
	}
	p, err := q.ProjectGet(ctx, projects[0])
	if err != nil {
		return "", "", notFound("project", err)
	}
	if p.PaymentTerms == nil {
		return "", "", nil
	}
	today := s.today()
	return today.Format(dateLayout), today.AddDate(0, 0, int(*p.PaymentTerms)).Format(dateLayout), nil
}
