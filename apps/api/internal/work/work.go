// Package work is freelancer work management: projects, contracts, estimates
// (quotes), work logs and expenses, and billing work and expenses onto invoices.
//
// Rules:
//   - Money is calculated only with internal/money; estimates use the invoice
//     rules through invoicing.CheckDraft so a quote and the invoice made from
//     it always agree.
//   - Invoices are only ever created or extended through internal/invoicing
//     (CreateDraftTx, AppendToDraftTx), inside the same transaction that links
//     the work logs or expenses, so each is billed exactly once.
//   - A work log or expense is billed while its invoice_id is set. Deleting the
//     invoice draft clears the link in the database (ON DELETE SET NULL), which
//     unbills it.
//   - Records are archived, never deleted, and changes are written to audit_log.
package work

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"invoice-studio/api/internal/db/dbq"
	"invoice-studio/api/internal/invoicing"
	"invoice-studio/api/internal/platform/database"
	"invoice-studio/api/internal/platform/storage"
	"invoice-studio/api/internal/render"
)

const dateLayout = "2006-01-02"

// Amounts stay inside NUMERIC(20,4) with room for totals.
var maxAmount = decimal.New(1, 13)

// Service runs work-management operations against the database.
type Service struct {
	pool     *pgxpool.Pool
	store    storage.Storage
	renderer *render.Renderer
	invoices *invoicing.Service
	// Now returns the current time; tests may replace it.
	Now func() time.Time
}

// New returns a Service. renderer may be nil (estimate previews and PDFs then fail).
func New(pool *pgxpool.Pool, store storage.Storage, renderer *render.Renderer, invoices *invoicing.Service) *Service {
	return &Service{pool: pool, store: store, renderer: renderer, invoices: invoices, Now: time.Now}
}

// today is the current calendar date at UTC midnight, matching DATE columns.
func (s *Service) today() time.Time {
	y, m, d := s.Now().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func (s *Service) tx(ctx context.Context, fn func(tx pgx.Tx, q *dbq.Queries) error) error {
	return database.InTx(ctx, s.pool, func(tx pgx.Tx) error { return fn(tx, dbq.New(tx)) })
}

// ── errors ──────────────────────────────────────────────────────────────────

// NotFoundError means a record doesn't exist (HTTP 404). What names it, e.g. "project".
type NotFoundError struct{ What string }

func (e *NotFoundError) Error() string { return e.What + " not found" }

// FieldError is a problem with one request field, e.g. "body.lines[2].quantity".
type FieldError struct {
	Location string
	Message  string
}

// ValidationError lists everything wrong with a request (HTTP 422).
type ValidationError struct {
	Message string
	Fields  []FieldError
}

func (e *ValidationError) Error() string {
	parts := make([]string, 0, len(e.Fields))
	for _, f := range e.Fields {
		parts = append(parts, f.Location+": "+f.Message)
	}
	if len(parts) == 0 {
		return e.Message
	}
	return e.Message + " (" + strings.Join(parts, "; ") + ")"
}

// ConflictError means the request can't be done in the record's current state (HTTP 409).
type ConflictError struct{ Message string }

func (e *ConflictError) Error() string { return e.Message }

func conflict(format string, args ...any) error {
	return &ConflictError{Message: fmt.Sprintf(format, args...)}
}

func notFound(what string, err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return &NotFoundError{What: what}
	}
	return err
}

type fieldErrors []FieldError

func (fe *fieldErrors) add(loc, format string, args ...any) {
	*fe = append(*fe, FieldError{Location: loc, Message: fmt.Sprintf(format, args...)})
}

func (fe fieldErrors) err(msg string) error {
	if len(fe) == 0 {
		return nil
	}
	return &ValidationError{Message: msg, Fields: fe}
}

// ── parsing helpers ─────────────────────────────────────────────────────────

// parseDecimal parses a non-negative decimal string with at most places decimals.
func parseDecimal(fe *fieldErrors, loc, s string, places int32) (decimal.Decimal, bool) {
	v, err := decimal.NewFromString(strings.TrimSpace(s))
	switch {
	case strings.TrimSpace(s) == "":
		fe.add(loc, "enter a number, like 12.50")
	case err != nil:
		fe.add(loc, "must be a number, like 12.50")
	case v.IsNegative():
		fe.add(loc, "can't be negative")
	case !v.Equal(v.Round(places)):
		fe.add(loc, "use at most %d decimal places", places)
	case v.GreaterThanOrEqual(maxAmount):
		fe.add(loc, "is too large")
	default:
		return v, true
	}
	return decimal.Zero, false
}

func parseDate(fe *fieldErrors, loc, s string) (time.Time, bool) {
	t, err := time.Parse(dateLayout, strings.TrimSpace(s))
	if err != nil {
		fe.add(loc, "must be a date like 2027-01-05")
		return time.Time{}, false
	}
	return t, true
}

func parseOptionalDate(fe *fieldErrors, loc, s string) *time.Time {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	if t, ok := parseDate(fe, loc, s); ok {
		return &t
	}
	return nil
}

func parseOptionalID(fe *fieldErrors, loc, s string) *uuid.UUID {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	id, err := uuid.Parse(strings.TrimSpace(s))
	if err != nil {
		fe.add(loc, "must be a valid id")
		return nil
	}
	return &id
}

func likePattern(q string) string {
	q = strings.TrimSpace(q)
	if q == "" {
		return ""
	}
	return "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(q) + "%"
}

func dateString(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := t.Format(dateLayout)
	return &s
}

func idString(id *uuid.UUID) *string {
	if id == nil {
		return nil
	}
	s := id.String()
	return &s
}

func pageLimit(n int) int {
	if n <= 0 || n > 200 {
		return 50
	}
	return n
}

// ── cursors ─────────────────────────────────────────────────────────────────

func encodeCursor(parts ...string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(strings.Join(parts, "|")))
}

func decodeCursor(s string, n int) ([]string, bool) {
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return nil, false
	}
	parts := strings.Split(string(raw), "|")
	return parts, len(parts) == n
}

const badCursor = "is not a cursor from this list; start again from the first page"

// cursorTimeID decodes a (timestamp, id) cursor.
func cursorTimeID(fe *fieldErrors, s string) (time.Time, uuid.UUID) {
	parts, ok := decodeCursor(s, 2)
	if ok {
		at, err1 := time.Parse(time.RFC3339Nano, parts[0])
		id, err2 := uuid.Parse(parts[1])
		if err1 == nil && err2 == nil {
			return at, id
		}
	}
	fe.add("query.cursor", badCursor)
	return time.Time{}, uuid.Nil
}

// cursorDateTimeID decodes a (date, timestamp, id) cursor.
func cursorDateTimeID(fe *fieldErrors, s string) (time.Time, time.Time, uuid.UUID) {
	parts, ok := decodeCursor(s, 3)
	if ok {
		d, err1 := time.Parse(dateLayout, parts[0])
		at, err2 := time.Parse(time.RFC3339Nano, parts[1])
		id, err3 := uuid.Parse(parts[2])
		if err1 == nil && err2 == nil && err3 == nil {
			return d, at, id
		}
	}
	fe.add("query.cursor", badCursor)
	return time.Time{}, time.Time{}, uuid.Nil
}

func timeCursor(at time.Time, id uuid.UUID) string {
	return encodeCursor(at.UTC().Format(time.RFC3339Nano), id.String())
}

func dateTimeCursor(d, at time.Time, id uuid.UUID) string {
	return encodeCursor(d.Format(dateLayout), at.UTC().Format(time.RFC3339Nano), id.String())
}

// ── audit ───────────────────────────────────────────────────────────────────

func audit(ctx context.Context, q *dbq.Queries, action, entity string, id uuid.UUID, data map[string]any) error {
	if data == nil {
		data = map[string]any{}
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return err
	}
	return q.WorkInsertAudit(ctx, dbq.WorkInsertAuditParams{Action: action, EntityType: entity, EntityID: &id, Data: raw})
}

// activeClient loads a client that can take new work.
func activeClient(ctx context.Context, q *dbq.Queries, fe *fieldErrors, loc, raw string) (dbq.WorkGetClientRow, bool, error) {
	id, err := uuid.Parse(strings.TrimSpace(raw))
	if err != nil {
		fe.add(loc, "choose a client")
		return dbq.WorkGetClientRow{}, false, nil
	}
	c, err := q.WorkGetClient(ctx, id)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		fe.add(loc, "no client has this id")
		return c, false, nil
	case err != nil:
		return c, false, err
	case c.ArchivedAt != nil:
		fe.add(loc, "this client is archived; restore it or pick another")
		return c, false, nil
	}
	return c, true, nil
}
