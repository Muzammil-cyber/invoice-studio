// Package finance keeps the owner's accounts and the money moving through them:
// transactions, transfers between accounts, currency conversions, and where
// client payments landed (settlements, with their FX difference). Each of these
// is its own record, linked to the others (see docs/financial-rules.md,
// "International finance"). Balances are never stored; they are always the
// opening balance plus the transactions that are not voided.
package finance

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
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"invoice-studio/api/internal/db/dbq"
	"invoice-studio/api/internal/fx"
	"invoice-studio/api/internal/money"
)

// Service manages accounts and their money.
type Service struct {
	pool *pgxpool.Pool
	fx   *fx.Service
}

// New returns a Service. rates resolves exchange rates for settlements and the overview.
func New(pool *pgxpool.Pool, rates *fx.Service) *Service {
	return &Service{pool: pool, fx: rates}
}

// ErrorKind classifies an Error so the HTTP layer can pick a status code.
type ErrorKind int

const (
	NotFound ErrorKind = iota + 1
	Invalid
	Conflict
)

// Error is a user-facing problem with a request.
type Error struct {
	Kind    ErrorKind
	Field   string
	Message string
}

func (e *Error) Error() string { return e.Message }

func notFound(format string, args ...any) error {
	return &Error{Kind: NotFound, Message: fmt.Sprintf(format, args...)}
}

func invalid(field, format string, args ...any) error {
	return &Error{Kind: Invalid, Field: field, Message: fmt.Sprintf(format, args...)}
}

func conflict(format string, args ...any) error {
	return &Error{Kind: Conflict, Message: fmt.Sprintf(format, args...)}
}

// Idempotency identifies a request that may be retried with the same key.
type Idempotency struct {
	Key         string
	Scope       string
	RequestHash string
}

func currencyOf(code string) money.Currency {
	c, err := money.Lookup(code)
	if err != nil {
		return money.Currency{Code: strings.TrimSpace(code), MinorUnits: 2}
	}
	return c
}

func lookupCurrency(field, code string) (money.Currency, error) {
	c, err := money.Lookup(code)
	if err != nil {
		return money.Currency{}, invalid(field, "%q is not a supported currency. Pick one from the currency list.", code)
	}
	return c, nil
}

func amountString(c money.Currency, d decimal.Decimal) string {
	return c.Round(d).StringFixed(c.MinorUnits)
}

func dateString(t time.Time) string { return t.Format(time.DateOnly) }

func formatDate(t time.Time) string { return t.Format("2 Jan 2006") }

var maxAmount = decimal.New(1, 15)

// parseSigned parses an amount of any sign that fits c's minor units.
func parseSigned(c money.Currency, field, s string) (decimal.Decimal, error) {
	d, err := decimal.NewFromString(strings.TrimSpace(s))
	if err != nil {
		return decimal.Zero, invalid(field, "Enter the amount as a number, for example 950.00.")
	}
	if !c.Round(d).Equal(d) {
		if c.MinorUnits == 0 {
			return decimal.Zero, invalid(field, "%s amounts are whole numbers. Remove the decimal places.", c.Code)
		}
		return decimal.Zero, invalid(field, "%s amounts have at most %d decimal places.", c.Code, c.MinorUnits)
	}
	if d.Abs().GreaterThanOrEqual(maxAmount) {
		return decimal.Zero, invalid(field, "The amount is too large.")
	}
	return d, nil
}

// parsePositive parses an amount that must be more than zero.
func parsePositive(c money.Currency, field, s string) (decimal.Decimal, error) {
	d, err := parseSigned(c, field, s)
	if err != nil {
		return d, err
	}
	if !d.IsPositive() {
		return decimal.Zero, invalid(field, "The amount must be more than zero.")
	}
	return d, nil
}

// parseFee parses an optional fee: "" is zero, otherwise zero or more.
func parseFee(c money.Currency, field, s string) (decimal.Decimal, error) {
	if strings.TrimSpace(s) == "" {
		return decimal.Zero, nil
	}
	d, err := parseSigned(c, field, s)
	if err != nil {
		return d, err
	}
	if d.IsNegative() {
		return decimal.Zero, invalid(field, "Enter the fee as a positive amount; it is taken out of the account for you.")
	}
	return d, nil
}

func parseDate(field, s string) (time.Time, error) {
	t, err := time.Parse(time.DateOnly, strings.TrimSpace(s))
	if err != nil {
		return time.Time{}, invalid(field, "Enter the date as YYYY-MM-DD.")
	}
	return t, nil
}

func audit(ctx context.Context, q *dbq.Queries, action, entityType string, id uuid.UUID, data map[string]any) error {
	raw, err := json.Marshal(data)
	if err != nil {
		return err
	}
	return q.FinanceAddAudit(ctx, dbq.FinanceAddAuditParams{Action: action, EntityType: entityType, EntityID: &id, Data: raw})
}

// inTx runs fn in a transaction. With dryRun the work is rolled back after fn succeeds.
func (s *Service) inTx(ctx context.Context, dryRun bool, fn func(q *dbq.Queries) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := fn(dbq.New(tx)); err != nil {
		return err
	}
	if dryRun {
		return nil
	}
	return tx.Commit(ctx)
}

func isUniqueViolation(err error, constraint string) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == constraint
}

// idempotent runs fn once per idempotency key: a retry with the same key and
// request returns the stored result (replayed = true) instead of running fn
// again. With dryRun (or no key) fn just runs, and dryRun rolls it back.
func idempotent[T any](ctx context.Context, s *Service, idem *Idempotency, dryRun bool, fn func(q *dbq.Queries) (T, error)) (T, bool, error) {
	if dryRun {
		idem = nil
	}
	run := func() (T, bool, error) {
		var out T
		replayed := false
		err := s.inTx(ctx, dryRun, func(q *dbq.Queries) error {
			if idem != nil {
				prev, err := q.FinanceGetIdempotencyKey(ctx, dbq.FinanceGetIdempotencyKeyParams{Scope: idem.Scope, Key: idem.Key})
				switch {
				case err == nil:
					if prev.RequestHash != idem.RequestHash {
						return invalid("header.Idempotency-Key", "This Idempotency-Key was already used for a different request. Send a new key to record something new.")
					}
					replayed = true
					return json.Unmarshal(prev.Response, &out)
				case !errors.Is(err, pgx.ErrNoRows):
					return err
				}
			}
			v, err := fn(q)
			if err != nil {
				return err
			}
			out = v
			if idem != nil {
				raw, err := json.Marshal(v)
				if err != nil {
					return err
				}
				return q.FinanceSaveIdempotencyKey(ctx, dbq.FinanceSaveIdempotencyKeyParams{
					Key: idem.Key, Scope: idem.Scope, RequestHash: idem.RequestHash, Status: 201, Response: raw,
				})
			}
			return nil
		})
		return out, replayed, err
	}
	out, replayed, err := run()
	// Two requests with the same key at once: the second fails on the key's
	// primary key once the first commits, then replays its result.
	if idem != nil && isUniqueViolation(err, "idempotency_keys_pkey") {
		out, replayed, err = run()
	}
	return out, replayed, err
}

// Cursor helpers shared with fx.
var (
	encodeCursor = fx.EncodeCursor
	decodeCursor = fx.DecodeCursor
)

func encodeNameCursor(name string, id uuid.UUID) string {
	return base64.RawURLEncoding.EncodeToString([]byte(name + "|" + id.String()))
}

func decodeNameCursor(c string) (string, uuid.UUID, error) {
	raw, err := base64.RawURLEncoding.DecodeString(c)
	if err != nil {
		return "", uuid.Nil, err
	}
	i := strings.LastIndex(string(raw), "|")
	if i < 0 {
		return "", uuid.Nil, errors.New("bad cursor")
	}
	id, err := uuid.Parse(string(raw[i+1:]))
	return string(raw[:i]), id, err
}

func pageLimit(n int) int {
	if n <= 0 {
		n = 50
	}
	return min(n, 200)
}
