// Package recurring makes "usual monthly" invoices: schedules that copy the
// same lines, rates, currency, taxes, discount, terms and template onto a new
// invoice DRAFT every week, month, quarter or year.
//
// Rules:
//   - The job only ever creates drafts. It never issues, sends or emails.
//   - Each (schedule, period) gets at most one draft, even when several job runs
//     overlap: the period is claimed with a unique row in the same transaction
//     that creates the draft, and due schedules are locked with SKIP LOCKED.
//   - A run missed while the server was off is created once on the next run
//     (every missed period gets its own draft, each exactly once).
//   - Rates are copied exactly as stored on the schedule.
//   - Changing a schedule never changes drafts it already created.
package recurring

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/shopspring/decimal"

	"invoice-studio/api/internal/db/dbq"
	"invoice-studio/api/internal/invoicing"
	"invoice-studio/api/internal/locale"
	"invoice-studio/api/internal/money"
	"invoice-studio/api/internal/platform/database"
	"invoice-studio/api/internal/platform/jobs"
	"invoice-studio/api/internal/work"
)

const dateLayout = "2006-01-02"

// ErrNotFound means there is no such schedule.
var ErrNotFound = errors.New("recurring schedule not found")

// Schedule statuses.
const (
	StatusActive = "active"
	StatusPaused = "paused"
	StatusEnded  = "ended"
)

// maxRunsPerPass bounds one RunDue call; the rest is picked up next time.
const maxRunsPerPass = 500

// Service manages schedules and creates their drafts.
type Service struct {
	pool     *pgxpool.Pool
	invoices *invoicing.Service
	log      *slog.Logger
	// Now returns the current time; tests may replace it.
	Now func() time.Time
}

// New returns a Service. log may be nil.
func New(pool *pgxpool.Pool, invoices *invoicing.Service, log *slog.Logger) *Service {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Service{pool: pool, invoices: invoices, log: log, Now: time.Now}
}

// today is the server's calendar date at UTC midnight, like DATE columns.
func (s *Service) today() time.Time { return dateOnly(s.Now()) }

func validation(msg string, fields ...invoicing.FieldError) error {
	return &invoicing.ValidationError{Message: msg, Fields: fields}
}

func conflict(format string, args ...any) error {
	return &invoicing.ConflictError{Message: fmt.Sprintf(format, args...)}
}

// rule validates the timing part of an input.
func (s *Service) rule(in RecurringRuleInput) (Rule, *time.Time, *int32, error) {
	var fe []invoicing.FieldError
	add := func(loc, msg string) { fe = append(fe, invoicing.FieldError{Location: loc, Message: msg}) }
	r := Rule{Frequency: in.Frequency, Interval: 1, LastDay: in.LastDayOfMonth, Start: s.today()}
	switch in.Frequency {
	case Daily, Weekly, Monthly, Quarterly, Yearly:
	default:
		add("body.frequency", "choose daily, weekly, monthly, quarterly or yearly")
	}
	if in.Interval != nil {
		switch {
		case *in.Interval < 1 || *in.Interval > 366:
			add("body.interval", "repeat every 1 to 366")
		case in.Frequency == Quarterly && *in.Interval != 1:
			add("body.interval", "for every few months, choose monthly and set the number of months")
		default:
			r.Interval = *in.Interval
		}
	}
	if in.DayOfMonth != nil {
		if *in.DayOfMonth < 1 || *in.DayOfMonth > 31 {
			add("body.dayOfMonth", "the day must be between 1 and 31")
		} else if r.stepDays() == 0 {
			r.DayOfMonth = *in.DayOfMonth
		}
	}
	if r.stepDays() > 0 {
		r.LastDay = false
	}
	if in.StartDate != "" {
		t, err := time.Parse(dateLayout, in.StartDate)
		if err != nil {
			add("body.startDate", "must be a date like 2027-01-01")
		} else {
			r.Start = t
		}
	}
	var end *time.Time
	if in.EndDate != "" {
		t, err := time.Parse(dateLayout, in.EndDate)
		switch {
		case err != nil:
			add("body.endDate", "must be a date like 2027-12-31")
		case t.Before(r.Start):
			add("body.endDate", "the end date can't be before the start date")
		default:
			end = &t
		}
	}
	var maxRuns *int32
	if in.MaxRuns != nil {
		if *in.MaxRuns < 1 || *in.MaxRuns > 1000 {
			add("body.maxRuns", "the number of drafts must be between 1 and 1000")
		} else {
			n := int32(*in.MaxRuns)
			maxRuns = &n
		}
	}
	if len(fe) > 0 {
		return r, nil, nil, validation("the schedule has problems", fe...)
	}
	return r, end, maxRuns, nil
}

// link is the project a schedule bills, if any.
type link struct {
	projectID *uuid.UUID
	billTime  bool
}

// applyLink checks the project against the input and makes the input follow it:
// the project's client and currency win.
func applyLink(ctx context.Context, q *dbq.Queries, in *RecurringScheduleInput, l link) error {
	if l.projectID == nil {
		if l.billTime {
			return validation("the schedule has problems", invoicing.FieldError{Location: "body.projectId", Message: "choose the project whose time should be billed"})
		}
		return nil
	}
	p, err := q.ProjectGet(ctx, *l.projectID)
	if errors.Is(err, pgx.ErrNoRows) {
		return validation("the schedule has problems", invoicing.FieldError{Location: "body.projectId", Message: "there is no such project"})
	}
	if err != nil {
		return err
	}
	if in.ClientID != "" && in.ClientID != p.ClientID.String() {
		return validation("the schedule has problems", invoicing.FieldError{Location: "body.clientId", Message: "this project belongs to another client"})
	}
	in.ClientID, in.Currency = p.ClientID.String(), p.Currency
	return nil
}

// content is a schedule's validated draft content.
type content struct {
	checked invoicing.CheckedDraft
	terms   int32
}

func (s *Service) checkContent(ctx context.Context, q *dbq.Queries, in RecurringScheduleInput, l link) (content, error) {
	if err := applyLink(ctx, q, &in, l); err != nil {
		return content{}, err
	}
	if l.billTime {
		// The lines come from logged time; a stand-in lets the rest be checked
		// by the invoice rules.
		in.Lines = []invoicing.InvoiceLineInput{{Description: "Time", Quantity: "1", UnitPrice: "0"}}
		in.Charges = nil
	}
	lines := make([]invoicing.InvoiceLineInput, len(in.Lines))
	for i, l := range in.Lines {
		l.Source = "" // a schedule's lines are not billed from work or expenses
		lines[i] = l
	}
	charges := make([]invoicing.InvoiceChargeInput, len(in.Charges))
	for i, c := range in.Charges {
		c.Source = ""
		charges[i] = c
	}
	if len(lines) == 0 {
		return content{}, validation("the schedule has problems", invoicing.FieldError{Location: "body.lines", Message: "add at least one line"})
	}
	c, err := invoicing.CheckDraft(ctx, q, invoicing.InvoiceDraftInput{
		BusinessProfileID: in.BusinessProfileID, ClientID: in.ClientID, Currency: in.Currency,
		Title: in.Title, Reference: in.Reference, Notes: in.Notes, Footer: in.Footer, TemplateID: in.TemplateID,
		Discount: in.Discount, TaxBase: in.TaxBase, Lines: lines, Taxes: in.Taxes, Charges: charges,
	}, s.today())
	if err != nil {
		return content{}, err
	}
	terms := int32(c.DueDate.Sub(c.IssueDate).Hours() / 24)
	if in.PaymentTermsDays != nil {
		if *in.PaymentTermsDays < 0 || *in.PaymentTermsDays > 365 {
			return content{}, validation("the schedule has problems", invoicing.FieldError{Location: "body.paymentTermsDays", Message: "payment terms must be between 0 and 365 days"})
		}
		terms = int32(*in.PaymentTermsDays)
	}
	if l.billTime {
		c.Lines = nil
	}
	return content{checked: c, terms: terms}, nil
}

func writeContent(ctx context.Context, q *dbq.Queries, id uuid.UUID, c invoicing.CheckedDraft) error {
	if err := q.RecurringDeleteLines(ctx, id); err != nil {
		return err
	}
	if err := q.RecurringDeleteTaxes(ctx, id); err != nil {
		return err
	}
	if err := q.RecurringDeleteCharges(ctx, id); err != nil {
		return err
	}
	for i, l := range c.Lines {
		if err := q.RecurringCreateLine(ctx, dbq.RecurringCreateLineParams{
			ScheduleID: id, Position: int32(i), Description: l.Description, Details: l.Details,
			Quantity: l.Quantity, Unit: l.Unit, UnitPrice: l.UnitPrice,
		}); err != nil {
			return err
		}
	}
	for i, t := range c.Taxes {
		if err := q.RecurringCreateTax(ctx, dbq.RecurringCreateTaxParams{ScheduleID: id, Position: int32(i), Name: t.Name, Rate: t.Rate}); err != nil {
			return err
		}
	}
	for i, ch := range c.Charges {
		if err := q.RecurringCreateCharge(ctx, dbq.RecurringCreateChargeParams{ScheduleID: id, Position: int32(i), Name: ch.Name, Amount: ch.Amount}); err != nil {
			return err
		}
	}
	return nil
}

func discountColumns(d *money.Discount) (*string, *decimal.Decimal) {
	if d == nil {
		return nil, nil
	}
	k, v := string(d.Kind), d.Value
	return &k, &v
}

func audit(ctx context.Context, q *dbq.Queries, action string, id uuid.UUID, data map[string]any) error {
	raw, err := json.Marshal(data)
	if err != nil {
		return err
	}
	return q.RecurringInsertAudit(ctx, dbq.RecurringInsertAuditParams{Action: action, EntityType: "recurring_schedule", EntityID: &id, Data: raw})
}

func defaultName(clientName string, r Rule) string {
	return clientName + " – " + strings.ToLower(r.Cadence())
}

// limitsReached reports whether a schedule with this many drafts must stop
// before run date next.
func limitsReached(next time.Time, end *time.Time, maxRuns *int32, runs int32) bool {
	return (end != nil && next.After(*end)) || (maxRuns != nil && runs >= *maxRuns)
}

// Create saves a new schedule.
func (s *Service) Create(ctx context.Context, in RecurringScheduleInput) (RecurringSchedule, error) {
	return s.create(ctx, in, nil)
}

func (s *Service) create(ctx context.Context, in RecurringScheduleInput, source *uuid.UUID) (RecurringSchedule, error) {
	r, end, maxRuns, err := s.rule(in.RecurringRuleInput)
	if err != nil {
		return RecurringSchedule{}, err
	}
	bills := link{billTime: in.BillTime != nil && *in.BillTime}
	if in.ProjectID != "" {
		pid, err := uuid.Parse(in.ProjectID)
		if err != nil {
			return RecurringSchedule{}, validation("the schedule has problems", invoicing.FieldError{Location: "body.projectId", Message: "must be a valid id"})
		}
		bills.projectID = &pid
	}
	var id uuid.UUID
	err = database.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		c, err := s.checkContent(ctx, q, in, bills)
		if err != nil {
			return err
		}
		name := strings.TrimSpace(in.Name)
		if name == "" {
			name = defaultName(c.checked.Client.Name, r)
		}
		next := s.firstRun(r, in.BackfillPast, time.Time{})
		status := StatusActive
		var nextPtr *time.Time
		if limitsReached(next, end, maxRuns, 0) {
			status = StatusEnded
		} else {
			nextPtr = &next
		}
		kind, value := discountColumns(c.checked.Discount)
		row, err := q.RecurringCreate(ctx, dbq.RecurringCreateParams{
			BusinessProfileID: c.checked.Profile.ID, ClientID: c.checked.Client.ID, Name: name, Frequency: r.Frequency,
			DayOfMonth: dayColumn(r), LastDayOfMonth: r.LastDay, StartDate: r.Start, NextRunDate: nextPtr,
			EndDate: end, MaxRuns: maxRuns, Currency: c.checked.Currency.Code, Title: c.checked.Title,
			Reference: c.checked.Reference, Notes: c.checked.Notes, Footer: c.checked.Footer, TemplateID: c.checked.TemplateID,
			TaxBase: string(c.checked.TaxBase), DiscountKind: kind, DiscountValue: value, PaymentTermsDays: c.terms,
			SourceInvoiceID: source, RepeatEvery: int32(r.Interval), ProjectID: bills.projectID, BillTime: bills.billTime,
		})
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.Code == "23505" {
			return conflict("this project already has a billing schedule; change that one instead")
		}
		if err != nil {
			return err
		}
		if status == StatusEnded {
			if row, err = q.RecurringSetState(ctx, dbq.RecurringSetStateParams{ID: row.ID, Status: StatusEnded}); err != nil {
				return err
			}
		}
		id = row.ID
		if err := writeContent(ctx, q, id, c.checked); err != nil {
			return err
		}
		data := map[string]any{"name": name, "frequency": r.Frequency}
		if source != nil {
			data["sourceInvoiceId"] = source.String()
		}
		return audit(ctx, q, "recurring.created", id, data)
	})
	if err != nil {
		return RecurringSchedule{}, err
	}
	return s.Get(ctx, id)
}

func dayColumn(r Rule) *int32 {
	if r.stepDays() > 0 || r.DayOfMonth == 0 {
		return nil
	}
	d := int32(r.DayOfMonth)
	return &d
}

// CreateFromInvoice makes a schedule that copies an existing invoice.
func (s *Service) CreateFromInvoice(ctx context.Context, in RecurringFromInvoiceInput) (RecurringSchedule, error) {
	id, err := uuid.Parse(in.InvoiceID)
	if err != nil {
		return RecurringSchedule{}, validation("the schedule has problems", invoicing.FieldError{Location: "body.invoiceId", Message: "must be a valid id"})
	}
	inv, err := s.invoices.Get(ctx, id)
	if err != nil {
		return RecurringSchedule{}, err
	}
	notes, footer := inv.Notes, inv.Footer
	sched := RecurringScheduleInput{
		RecurringRuleInput: in.RecurringRuleInput, Name: in.Name,
		BusinessProfileID: inv.BusinessProfileID, ClientID: inv.ClientID, Currency: inv.Currency,
		Title: inv.Title, Reference: inv.Reference, Notes: &notes, Footer: &footer, TemplateID: inv.TemplateID,
		Discount: inv.Discount, TaxBase: inv.TaxBase,
	}
	if inv.IssueDate != nil && inv.DueDate != nil {
		a, _ := time.Parse(dateLayout, *inv.IssueDate)
		b, _ := time.Parse(dateLayout, *inv.DueDate)
		days := int(b.Sub(a).Hours() / 24)
		sched.PaymentTermsDays = &days
	}
	for _, l := range inv.Lines {
		sched.Lines = append(sched.Lines, invoicing.InvoiceLineInput{
			Description: l.Description, Details: l.Details, Quantity: l.Quantity, Unit: l.Unit, UnitPrice: l.UnitPrice,
		})
	}
	for _, t := range inv.Taxes {
		sched.Taxes = append(sched.Taxes, invoicing.InvoiceTaxInput{Name: t.Name, Rate: t.Rate})
	}
	for _, c := range inv.Charges {
		sched.Charges = append(sched.Charges, invoicing.InvoiceChargeInput{Name: c.Name, Amount: c.Amount})
	}
	if len(sched.Lines) == 0 {
		return RecurringSchedule{}, conflict("this invoice has no lines to repeat; add lines first")
	}
	return s.create(ctx, sched, &id)
}

// Update replaces a schedule's timing and content. Drafts it already created
// are not changed. When the timing changes, the next run is the first one on
// or after today (and the start date); periods already handled are never
// created again.
func (s *Service) Update(ctx context.Context, id uuid.UUID, in RecurringScheduleInput) (RecurringSchedule, error) {
	r, end, maxRuns, err := s.rule(in.RecurringRuleInput)
	if err != nil {
		return RecurringSchedule{}, err
	}
	err = database.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		cur, err := q.RecurringGetForUpdate(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		bills := link{projectID: cur.ProjectID, billTime: cur.BillTime}
		if in.BillTime != nil {
			bills.billTime = *in.BillTime
		}
		c, err := s.checkContent(ctx, q, in, bills)
		if err != nil {
			return err
		}
		name := strings.TrimSpace(in.Name)
		if name == "" {
			name = cur.Name
		}
		old := ruleOf(cur)
		next := cur.NextRunDate
		if old != r || in.BackfillPast {
			last, err := lastRun(ctx, q, id)
			if err != nil {
				return err
			}
			n := s.firstRun(r, in.BackfillPast, last)
			next = &n
		}
		status := cur.Status
		if status != StatusEnded && next != nil && limitsReached(*next, end, maxRuns, cur.RunsCreated) {
			status, next = StatusEnded, nil
		}
		if status == StatusEnded {
			next = nil
		}
		kind, value := discountColumns(c.checked.Discount)
		if _, err := q.RecurringUpdate(ctx, dbq.RecurringUpdateParams{
			ID: id, BusinessProfileID: c.checked.Profile.ID, ClientID: c.checked.Client.ID, Name: name, Frequency: r.Frequency,
			RepeatEvery: int32(r.Interval), BillTime: bills.billTime,
			DayOfMonth: dayColumn(r), LastDayOfMonth: r.LastDay, StartDate: r.Start, NextRunDate: next,
			EndDate: end, MaxRuns: maxRuns, Status: status, Currency: c.checked.Currency.Code, Title: c.checked.Title,
			Reference: c.checked.Reference, Notes: c.checked.Notes, Footer: c.checked.Footer, TemplateID: c.checked.TemplateID,
			TaxBase: string(c.checked.TaxBase), DiscountKind: kind, DiscountValue: value, PaymentTermsDays: c.terms,
		}); err != nil {
			return err
		}
		if err := writeContent(ctx, q, id, c.checked); err != nil {
			return err
		}
		return audit(ctx, q, "recurring.updated", id, map[string]any{"name": name, "frequency": r.Frequency})
	})
	if err != nil {
		return RecurringSchedule{}, err
	}
	return s.Get(ctx, id)
}

// projectOver reports whether a project's end date leaves nothing to bill on
// date. A fixed amount stops at the end date. Hours are billed after they are
// worked, so the first run on or after the end date still happens.
func projectOver(r Rule, billTime bool, end *time.Time, date time.Time) bool {
	if end == nil {
		return false
	}
	if billTime {
		return r.FirstOnOrAfter(*end).Before(date)
	}
	return date.After(*end)
}

// firstRun is the next date a new or re-timed schedule runs. A start date in
// the past only sets the rhythm (such as "day 1") unless backfill asks for the
// past periods too. Nothing on or before last, the latest run made, repeats.
// Runs missed later, while the server is off, are always caught up.
func (s *Service) firstRun(r Rule, backfill bool, last time.Time) time.Time {
	from := r.Start
	if !backfill {
		from = maxDate(from, s.today())
	}
	if !last.IsZero() {
		from = maxDate(from, last.AddDate(0, 0, 1))
	}
	return r.FirstOnOrAfter(from)
}

// lastRun is the date of a schedule's latest run, or zero when it has none.
func lastRun(ctx context.Context, q *dbq.Queries, id uuid.UUID) (time.Time, error) {
	d, err := q.RecurringLastRunDate(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, nil
	}
	return d, err
}

// PastDrafts counts the drafts backfillPast would create for a rule, for a new
// schedule or, with scheduleID, one being re-timed.
func (s *Service) PastDrafts(ctx context.Context, in RecurringRuleInput, scheduleID *uuid.UUID) (RecurringPastDrafts, error) {
	var out RecurringPastDrafts
	r, end, maxRuns, err := s.rule(in)
	if err != nil {
		return out, err
	}
	var last time.Time
	var made int32
	if scheduleID != nil {
		q := dbq.New(s.pool)
		sched, err := s.Get(ctx, *scheduleID)
		if err != nil {
			return out, err
		}
		made = int32(sched.RunsCreated) //nolint:gosec // bounded by the runs table
		if last, err = lastRun(ctx, q, *scheduleID); err != nil {
			return out, err
		}
	}
	// 1000 is more than any sensible back-fill, and bounds a start date typed years off.
	for d := s.firstRun(r, true, last); d.Before(s.today()) && out.Count < 1000; d = r.After(d) {
		if limitsReached(d, end, maxRuns, made+int32(out.Count)) { //nolint:gosec // at most 1000
			break
		}
		out.Count++
	}
	if next := s.firstRun(r, false, last); !limitsReached(next, end, maxRuns, made) {
		v := next.Format(dateLayout)
		out.FirstDate = &v
	}
	return out, nil
}

func ruleOf(r dbq.RecurringSchedule) Rule {
	out := Rule{Frequency: r.Frequency, Interval: int(r.RepeatEvery), LastDay: r.LastDayOfMonth, Start: r.StartDate}
	if r.DayOfMonth != nil {
		out.DayOfMonth = int(*r.DayOfMonth)
	}
	return out
}

func maxDate(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

// Pause stops a schedule from creating drafts until it is resumed.
func (s *Service) Pause(ctx context.Context, id uuid.UUID) (RecurringSchedule, error) {
	return s.setStatus(ctx, id, "recurring.paused", func(cur dbq.RecurringSchedule) (string, *time.Time, error) {
		if cur.Status != StatusActive {
			return "", nil, conflict("only an active schedule can be paused; this one is %s", cur.Status)
		}
		return StatusPaused, cur.NextRunDate, nil
	})
}

// Resume restarts a paused or ended schedule. Periods that passed while it was
// paused are skipped: the next run is the first one on or after today.
func (s *Service) Resume(ctx context.Context, id uuid.UUID) (RecurringSchedule, error) {
	return s.setStatus(ctx, id, "recurring.resumed", func(cur dbq.RecurringSchedule) (string, *time.Time, error) {
		if cur.Status == StatusActive {
			return "", nil, conflict("this schedule is already active")
		}
		r := ruleOf(cur)
		from := maxDate(r.Start, s.today())
		if cur.NextRunDate != nil {
			from = maxDate(from, *cur.NextRunDate)
		}
		next := r.FirstOnOrAfter(from)
		if limitsReached(next, cur.EndDate, cur.MaxRuns, cur.RunsCreated) {
			return "", nil, conflict("this schedule has reached its end date or number of drafts; change those first")
		}
		return StatusActive, &next, nil
	})
}

// End stops a schedule for good (it can still be resumed later). Its drafts stay.
func (s *Service) End(ctx context.Context, id uuid.UUID) (RecurringSchedule, error) {
	return s.setStatus(ctx, id, "recurring.ended", func(cur dbq.RecurringSchedule) (string, *time.Time, error) {
		if cur.Status == StatusEnded {
			return "", nil, conflict("this schedule has already ended")
		}
		return StatusEnded, nil, nil
	})
}

func (s *Service) setStatus(ctx context.Context, id uuid.UUID, action string, decide func(dbq.RecurringSchedule) (string, *time.Time, error)) (RecurringSchedule, error) {
	err := database.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		cur, err := q.RecurringGetForUpdate(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		status, next, err := decide(cur)
		if err != nil {
			return err
		}
		if _, err := q.RecurringSetState(ctx, dbq.RecurringSetStateParams{
			ID: id, Status: status, NextRunDate: next, RunsCreated: cur.RunsCreated,
		}); err != nil {
			return err
		}
		return audit(ctx, q, action, id, map[string]any{"from": cur.Status, "to": status})
	})
	if err != nil {
		return RecurringSchedule{}, err
	}
	return s.Get(ctx, id)
}

// RunDue creates the drafts of every active schedule whose next run date is
// today or earlier, catching up on every missed period. Safe to call from
// several processes at once: each period's draft is created exactly once.
func (s *Service) RunDue(ctx context.Context) (RecurringRunResult, error) {
	res := RecurringRunResult{Invoices: []string{}}
	today := s.today()
	skip := []uuid.UUID{}
	for range maxRunsPerPass {
		var sched dbq.RecurringSchedule
		var created *uuid.UUID
		found := false
		err := database.InTx(ctx, s.pool, func(tx pgx.Tx) error {
			q := dbq.New(tx)
			row, err := q.RecurringLockNextDue(ctx, dbq.RecurringLockNextDueParams{Today: today, Skip: skip})
			if errors.Is(err, pgx.ErrNoRows) {
				return nil
			}
			if err != nil {
				return err
			}
			found, sched = true, row
			created, err = s.runOnce(ctx, tx, q, row)
			return err
		})
		if !found && err == nil {
			break
		}
		if err != nil {
			if !found || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				return res, err
			}
			// The draft could not be made (for example the client was archived).
			// Record why, leave the run date as it is (it is retried next time)
			// and carry on with other schedules.
			res.Failed++
			skip = append(skip, sched.ID)
			msg := errorText(err)
			s.log.Warn("recurring draft not created", "schedule", sched.ID, "error", msg)
			if err := dbq.New(s.pool).RecurringSetError(ctx, dbq.RecurringSetErrorParams{ID: sched.ID, LastError: msg}); err != nil {
				return res, err
			}
			continue
		}
		if created != nil {
			res.Created++
			res.Invoices = append(res.Invoices, created.String())
		}
	}
	return res, nil
}

func errorText(err error) string {
	msg := err.Error()
	var ve *invoicing.ValidationError
	if errors.As(err, &ve) && len(ve.Fields) > 0 {
		parts := make([]string, 0, len(ve.Fields))
		for _, f := range ve.Fields {
			parts = append(parts, f.Message)
		}
		msg = strings.Join(parts, "; ")
	}
	if len(msg) > 500 {
		msg = msg[:500]
	}
	return msg
}

// runOnce handles one due run of a locked schedule: claims its period, creates
// the draft (unless the period was already handled) and moves the schedule on.
func (s *Service) runOnce(ctx context.Context, tx pgx.Tx, q *dbq.Queries, sched dbq.RecurringSchedule) (*uuid.UUID, error) {
	r := ruleOf(sched)
	runDate := *sched.NextRunDate
	runs := sched.RunsCreated
	if limitsReached(runDate, sched.EndDate, sched.MaxRuns, runs) {
		_, err := q.RecurringSetState(ctx, dbq.RecurringSetStateParams{ID: sched.ID, Status: StatusEnded, RunsCreated: runs})
		if err == nil {
			err = audit(ctx, q, "recurring.ended", sched.ID, map[string]any{"reason": "limit reached"})
		}
		return nil, err
	}
	start, end := r.Period(runDate)
	var created *uuid.UUID
	// A project that is paused, done or archived is not billed: its periods
	// pass without a draft, so resuming it doesn't create a backlog.
	var project *dbq.ProjectGetRow
	if sched.ProjectID != nil {
		p, err := q.ProjectGet(ctx, *sched.ProjectID)
		if err != nil {
			return nil, err
		}
		project = &p
		if p.Status != "active" {
			return nil, s.advance(ctx, q, sched, r.After(runDate), runs)
		}
		// Nor is one whose end date has passed; moving the date picks it up again.
		if projectOver(r, sched.BillTime, p.EndDate, runDate) {
			return nil, s.advance(ctx, q, sched, r.After(runDate), runs)
		}
	}
	run, err := q.RecurringInsertRun(ctx, dbq.RecurringInsertRunParams{ScheduleID: sched.ID, RunDate: runDate, PeriodStart: start, PeriodEnd: end})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		// Already handled (by a concurrent run, or before a timing change).
	case err != nil:
		return nil, err
	default:
		in, err := s.draftInput(ctx, q, sched, runDate, start, end)
		if err != nil {
			return nil, err
		}
		if project != nil {
			// The project's terms, else the client's, else the profile's.
			in.DueDate = ""
			if project.PaymentTerms != nil {
				in.DueDate = runDate.AddDate(0, 0, int(*project.PaymentTerms)).Format(dateLayout)
			}
		}
		data := map[string]any{"source": "recurring", "scheduleId": sched.ID.String(), "periodStart": start.Format(dateLayout)}
		var id uuid.UUID
		if sched.BillTime {
			var billed bool
			// The run after the project's end bills only what was logged within it.
			upTo := runDate
			if project.EndDate != nil && project.EndDate.Before(upTo) {
				upTo = *project.EndDate
			}
			id, billed, err = work.BillProjectTx(ctx, tx, s.invoices, project.ID, upTo, in, data)
			if err == nil && !billed {
				// Nothing logged: no draft, and time logged later goes on the next one.
				if err := q.RecurringDeleteRun(ctx, run.ID); err != nil {
					return nil, err
				}
				return nil, s.advance(ctx, q, sched, r.After(runDate), runs)
			}
		} else {
			id, err = s.invoices.CreateDraftFromTx(ctx, tx, in, data)
		}
		if err != nil {
			return nil, err
		}
		if err := q.RecurringSetRunInvoice(ctx, dbq.RecurringSetRunInvoiceParams{ID: run.ID, InvoiceID: &id}); err != nil {
			return nil, err
		}
		runs++
		created = &id
		if err := audit(ctx, q, "recurring.draft_created", sched.ID, map[string]any{
			"invoiceId": id.String(), "runDate": runDate.Format(dateLayout),
			"periodStart": start.Format(dateLayout), "periodEnd": end.Format(dateLayout),
		}); err != nil {
			return nil, err
		}
	}
	if err := s.advance(ctx, q, sched, r.After(runDate), runs); err != nil {
		return nil, err
	}
	return created, nil
}

// advance moves a schedule on to its next run, ending it when that was the last.
func (s *Service) advance(ctx context.Context, q *dbq.Queries, sched dbq.RecurringSchedule, next time.Time, runs int32) error {
	status, nextPtr := StatusActive, &next
	if limitsReached(next, sched.EndDate, sched.MaxRuns, runs) {
		status, nextPtr = StatusEnded, nil
	}
	if _, err := q.RecurringSetState(ctx, dbq.RecurringSetStateParams{ID: sched.ID, Status: status, NextRunDate: nextPtr, RunsCreated: runs}); err != nil {
		return err
	}
	if status == StatusEnded {
		return audit(ctx, q, "recurring.ended", sched.ID, map[string]any{"reason": "last run"})
	}
	return nil
}

// draftInput is the invoice draft for one run: the schedule's content with
// placeholders filled in, dated on the run date.
func (s *Service) draftInput(ctx context.Context, q *dbq.Queries, sched dbq.RecurringSchedule, runDate, start, end time.Time) (invoicing.InvoiceDraftInput, error) {
	lines, err := q.RecurringListLines(ctx, sched.ID)
	if err != nil {
		return invoicing.InvoiceDraftInput{}, err
	}
	taxes, err := q.RecurringListTaxes(ctx, sched.ID)
	if err != nil {
		return invoicing.InvoiceDraftInput{}, err
	}
	charges, err := q.RecurringListCharges(ctx, sched.ID)
	if err != nil {
		return invoicing.InvoiceDraftInput{}, err
	}
	loc := locale.Default
	if p, err := q.GetBusinessProfile(ctx, sched.BusinessProfileID); err == nil {
		loc = locale.Normalize(p.Locale)
	}
	render := func(t string) string { return Render(t, loc, runDate, start, end) }
	notes, footer := render(sched.Notes), sched.Footer
	in := invoicing.InvoiceDraftInput{
		BusinessProfileID: sched.BusinessProfileID.String(), ClientID: sched.ClientID.String(), Currency: sched.Currency,
		IssueDate: runDate.Format(dateLayout), DueDate: runDate.AddDate(0, 0, int(sched.PaymentTermsDays)).Format(dateLayout),
		Title: render(sched.Title), Reference: render(sched.Reference), Notes: &notes, Footer: &footer,
		TemplateID: sched.TemplateID, TaxBase: sched.TaxBase,
	}
	if sched.DiscountKind != nil && sched.DiscountValue != nil {
		in.Discount = &invoicing.InvoiceDiscount{Kind: *sched.DiscountKind, Value: sched.DiscountValue.String()}
	}
	for _, l := range lines {
		in.Lines = append(in.Lines, invoicing.InvoiceLineInput{
			Description: truncate(render(l.Description), 500), Details: truncate(render(l.Details), 4000),
			Quantity: l.Quantity.String(), Unit: l.Unit, UnitPrice: l.UnitPrice.String(),
		})
	}
	for _, t := range taxes {
		in.Taxes = append(in.Taxes, invoicing.InvoiceTaxInput{Name: t.Name, Rate: t.Rate.String()})
	}
	for _, c := range charges {
		in.Charges = append(in.Charges, invoicing.InvoiceChargeInput{Name: c.Name, Amount: c.Amount.String()})
	}
	in.Title = truncate(in.Title, 100)
	in.Reference = truncate(in.Reference, 200)
	return in, nil
}

func truncate(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// DraftsToReview lists drafts created by schedules that are still drafts.
func (s *Service) DraftsToReview(ctx context.Context) ([]RecurringDraft, error) {
	rows, err := dbq.New(s.pool).RecurringDraftsToReview(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]RecurringDraft, 0, len(rows))
	for _, r := range rows {
		total := r.Total.String()
		if cur, err := money.Lookup(r.Currency); err == nil {
			total = r.Total.StringFixed(cur.MinorUnits)
		}
		out = append(out, RecurringDraft{
			InvoiceID: r.InvoiceID.String(), ScheduleID: r.ScheduleID.String(), ScheduleName: r.ScheduleName,
			ClientName: r.ClientName, Currency: r.Currency, Total: total, RunDate: r.RunDate.Format(dateLayout),
			PeriodStart: r.PeriodStart.Format(dateLayout), PeriodEnd: r.PeriodEnd.Format(dateLayout), CreatedAt: r.CreatedAt,
		})
	}
	return out, nil
}

// List returns every schedule (active first), optionally for one client.
func (s *Service) List(ctx context.Context, clientID *uuid.UUID) ([]RecurringSchedule, error) {
	q := dbq.New(s.pool)
	rows, err := q.RecurringList(ctx, clientID)
	if err != nil {
		return nil, err
	}
	out := make([]RecurringSchedule, 0, len(rows))
	for _, r := range rows {
		sched, err := s.toAPI(ctx, q, dbq.RecurringSchedule{
			ID: r.ID, BusinessProfileID: r.BusinessProfileID, ClientID: r.ClientID, Name: r.Name, Status: r.Status,
			Frequency: r.Frequency, DayOfMonth: r.DayOfMonth, LastDayOfMonth: r.LastDayOfMonth, StartDate: r.StartDate,
			NextRunDate: r.NextRunDate, EndDate: r.EndDate, MaxRuns: r.MaxRuns, RunsCreated: r.RunsCreated,
			Currency: r.Currency, Title: r.Title, Reference: r.Reference, Notes: r.Notes, Footer: r.Footer,
			TemplateID: r.TemplateID, TaxBase: r.TaxBase, DiscountKind: r.DiscountKind, DiscountValue: r.DiscountValue,
			PaymentTermsDays: r.PaymentTermsDays, SourceInvoiceID: r.SourceInvoiceID, LastError: r.LastError,
			CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt, RepeatEvery: r.RepeatEvery,
			ProjectID: r.ProjectID, BillTime: r.BillTime,
		}, r.ClientName, false)
		if err != nil {
			return nil, err
		}
		out = append(out, sched)
	}
	return out, nil
}

// Get returns one schedule with its recent runs.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (RecurringSchedule, error) {
	q := dbq.New(s.pool)
	row, err := q.RecurringGet(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return RecurringSchedule{}, ErrNotFound
	}
	if err != nil {
		return RecurringSchedule{}, err
	}
	c, err := q.GetClient(ctx, row.ClientID)
	if err != nil {
		return RecurringSchedule{}, err
	}
	return s.toAPI(ctx, q, row, c.Name, true)
}

func datePtr(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := t.Format(dateLayout)
	return &s
}

func intPtr(v *int32) *int {
	if v == nil {
		return nil
	}
	n := int(*v)
	return &n
}

func (s *Service) toAPI(ctx context.Context, q *dbq.Queries, r dbq.RecurringSchedule, clientName string, withRuns bool) (RecurringSchedule, error) {
	lines, err := q.RecurringListLines(ctx, r.ID)
	if err != nil {
		return RecurringSchedule{}, err
	}
	taxes, err := q.RecurringListTaxes(ctx, r.ID)
	if err != nil {
		return RecurringSchedule{}, err
	}
	charges, err := q.RecurringListCharges(ctx, r.ID)
	if err != nil {
		return RecurringSchedule{}, err
	}
	cur, err := money.Lookup(r.Currency)
	if err != nil {
		return RecurringSchedule{}, err
	}
	rule := ruleOf(r)
	out := RecurringSchedule{
		ID: r.ID.String(), Name: r.Name, Status: r.Status, BusinessProfileID: r.BusinessProfileID.String(),
		ClientID: r.ClientID.String(), ClientName: clientName, Frequency: r.Frequency, Interval: int(r.RepeatEvery), DayOfMonth: intPtr(r.DayOfMonth),
		LastDayOfMonth: r.LastDayOfMonth, StartDate: r.StartDate.Format(dateLayout), EndDate: datePtr(r.EndDate),
		MaxRuns: intPtr(r.MaxRuns), RunsCreated: int(r.RunsCreated), NextRunDate: datePtr(r.NextRunDate),
		Description: rule.Describe(), Currency: r.Currency, Title: r.Title, Reference: r.Reference, Notes: r.Notes,
		Footer: r.Footer, TemplateID: r.TemplateID, TaxBase: r.TaxBase, PaymentTermsDays: int(r.PaymentTermsDays),
		Lines: []RecurringLine{}, Taxes: []RecurringTax{}, Charges: []RecurringCharge{}, NextLinePreview: []string{},
		LastError: r.LastError, Runs: []RecurringRun{}, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
	out.BillTime = r.BillTime
	if r.ProjectID != nil {
		p, err := q.ProjectGet(ctx, *r.ProjectID)
		if err != nil {
			return RecurringSchedule{}, err
		}
		v := p.ID.String()
		out.ProjectID, out.ProjectName = &v, p.Name
		if p.PaymentTerms != nil {
			out.PaymentTermsDays = int(*p.PaymentTerms)
		}
		out.ProjectEndDate = datePtr(p.EndDate)
		if r.NextRunDate != nil && projectOver(rule, r.BillTime, p.EndDate, *r.NextRunDate) {
			r.NextRunDate, out.NextRunDate = nil, nil
		}
	}
	if r.SourceInvoiceID != nil {
		v := r.SourceInvoiceID.String()
		out.SourceInvoiceID = &v
	}
	in := money.Input{Currency: cur, TaxBase: money.TaxBase(r.TaxBase)}
	if r.DiscountKind != nil && r.DiscountValue != nil {
		v := r.DiscountValue.String()
		if *r.DiscountKind == string(money.DiscountFixed) {
			v = r.DiscountValue.StringFixed(cur.MinorUnits)
		}
		out.Discount = &invoicing.InvoiceDiscount{Kind: *r.DiscountKind, Value: v}
		in.Discount = &money.Discount{Kind: money.DiscountKind(*r.DiscountKind), Value: *r.DiscountValue}
	}
	loc := locale.Default
	if r.NextRunDate != nil {
		if p, err := q.GetBusinessProfile(ctx, r.BusinessProfileID); err == nil {
			loc = locale.Normalize(p.Locale)
		}
		ps, pe := rule.Period(*r.NextRunDate)
		out.NextPeriodStart, out.NextPeriodEnd = datePtr(&ps), datePtr(&pe)
		for _, l := range lines {
			out.NextLinePreview = append(out.NextLinePreview, Render(l.Description, loc, *r.NextRunDate, ps, pe))
		}
	}
	for _, l := range lines {
		out.Lines = append(out.Lines, RecurringLine{
			Description: l.Description, Details: l.Details, Quantity: l.Quantity.String(), Unit: l.Unit,
			UnitPrice: invoicing.UnitPriceString(l.UnitPrice, cur.MinorUnits),
		})
		in.Lines = append(in.Lines, money.Line{Quantity: l.Quantity, UnitPrice: l.UnitPrice})
	}
	for _, t := range taxes {
		out.Taxes = append(out.Taxes, RecurringTax{Name: t.Name, Rate: t.Rate.String()})
		in.Taxes = append(in.Taxes, money.Tax{Name: t.Name, Rate: t.Rate})
	}
	for _, c := range charges {
		out.Charges = append(out.Charges, RecurringCharge{Name: c.Name, Amount: c.Amount.StringFixed(cur.MinorUnits)})
		in.Charges = append(in.Charges, money.Charge{Name: c.Name, Amount: c.Amount})
	}
	out.Total = decimal.Zero.StringFixed(cur.MinorUnits)
	if res, err := money.Calculate(in); err == nil {
		out.Total = res.Total.StringFixed(cur.MinorUnits)
	}
	if withRuns {
		runs, err := q.RecurringListRuns(ctx, r.ID)
		if err != nil {
			return RecurringSchedule{}, err
		}
		for _, run := range runs {
			rr := RecurringRun{
				ID: run.ID.String(), RunDate: run.RunDate.Format(dateLayout), PeriodStart: run.PeriodStart.Format(dateLayout),
				PeriodEnd: run.PeriodEnd.Format(dateLayout), InvoiceStatus: run.InvoiceStatus, InvoiceNumber: run.InvoiceNumber,
			}
			if run.InvoiceID != nil {
				v := run.InvoiceID.String()
				rr.InvoiceID = &v
			}
			out.Runs = append(out.Runs, rr)
		}
	}
	return out, nil
}

// Args is the job that creates due drafts.
type Args struct{}

// Kind names the job in the queue.
func (Args) Kind() string { return "recurring.create_drafts" }

type worker struct {
	river.WorkerDefaults[Args]
	s *Service
}

func (w *worker) Work(ctx context.Context, _ *river.Job[Args]) error {
	res, err := w.s.RunDue(ctx)
	if err != nil {
		return err
	}
	if res.Created > 0 || res.Failed > 0 {
		w.s.log.Info("recurring drafts", "created", res.Created, "failed", res.Failed)
	}
	return nil
}

// Register adds the job that creates due drafts. It runs when the server
// starts (catching up on anything missed while it was off) and then every
// hour, so a new day's drafts appear soon after midnight server time.
func Register(m *jobs.Manager, s *Service) {
	jobs.AddWorker(m, &worker{s: s})
	m.Every(time.Hour, Args{}, jobs.RunOnStart())
}
