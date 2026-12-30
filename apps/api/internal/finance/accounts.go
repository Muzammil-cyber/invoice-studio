package finance

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"invoice-studio/api/internal/business"
	"invoice-studio/api/internal/db/dbq"
	"invoice-studio/api/internal/money"
)

// Account kinds. They are deliberately generic.
var accountKinds = map[string]bool{"bank": true, "wallet": true, "cash": true, "card": true}

// FinanceAccount is an account with its balance, computed from its transactions.
type FinanceAccount struct {
	ID               uuid.UUID  `json:"id"`
	Name             string     `json:"name" example:"Business current account"`
	Kind             string     `json:"kind" enum:"bank,wallet,cash,card"`
	Currency         string     `json:"currency" example:"USD"`
	Institution      string     `json:"institution" doc:"Bank or provider name, free text"`
	OpeningBalance   string     `json:"openingBalance" example:"0.00"`
	OpeningDate      string     `json:"openingDate" format:"date"`
	Notes            string     `json:"notes"`
	Balance          string     `json:"balance" example:"1250.00" doc:"Opening balance plus every transaction that is not voided"`
	TransactionCount int32      `json:"transactionCount"`
	Archived         bool       `json:"archived"`
	ArchivedAt       *time.Time `json:"archivedAt,omitempty"`
	CreatedAt        time.Time  `json:"createdAt"`
	UpdatedAt        time.Time  `json:"updatedAt"`

	PaymentDetails []business.PaymentLine `json:"paymentDetails" doc:"Printed on invoices of the business profiles paid into this account"`
}

// FinanceAccountInput creates or edits an account.
type FinanceAccountInput struct {
	Name           string `json:"name" minLength:"1" maxLength:"120"`
	Kind           string `json:"kind" enum:"bank,wallet,cash,card"`
	Currency       string `json:"currency" example:"USD"`
	Institution    string `json:"institution,omitempty" maxLength:"120"`
	OpeningBalance string `json:"openingBalance,omitempty" example:"0.00" doc:"Decimal string; may be negative (cards). Default 0."`
	OpeningDate    string `json:"openingDate" format:"date" doc:"Transactions can't be dated before this"`
	Notes          string `json:"notes,omitempty" maxLength:"2000"`
	// PaymentDetails are printed on invoices of the profiles paid into this account.
	PaymentDetails *[]business.PaymentLine `json:"paymentDetails,omitempty" maxItems:"12" doc:"What a client needs to pay into this account. Left out on update, the saved ones are kept"`
}

// FinanceAccountPage is one page of accounts, by name.
type FinanceAccountPage struct {
	Items      []FinanceAccount `json:"items"`
	NextCursor string           `json:"nextCursor" doc:"Pass as cursor to get the next page; empty on the last page"`
}

func toAccount(a dbq.FinancialAccount, total decimal.Decimal, count int32) FinanceAccount {
	c := currencyOf(a.Currency)
	return FinanceAccount{
		ID: a.ID, Name: a.Name, Kind: a.Kind, Currency: c.Code, Institution: a.Institution,
		OpeningBalance: amountString(c, a.OpeningBalance), OpeningDate: dateString(a.OpeningDate), Notes: a.Notes,
		PaymentDetails:   business.DecodePaymentDetails(a.PaymentDetails),
		Balance:          amountString(c, money.Balance(c, a.OpeningBalance, total)),
		TransactionCount: count, Archived: a.ArchivedAt != nil, ArchivedAt: a.ArchivedAt,
		CreatedAt: a.CreatedAt, UpdatedAt: a.UpdatedAt,
	}
}

func accountFromRow(r dbq.FinanceGetAccountRow) FinanceAccount {
	return toAccount(dbq.FinancialAccount{
		ID: r.ID, Name: r.Name, Kind: r.Kind, Currency: r.Currency, Institution: r.Institution,
		OpeningBalance: r.OpeningBalance, OpeningDate: r.OpeningDate, Notes: r.Notes, ArchivedAt: r.ArchivedAt,
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt, PaymentDetails: r.PaymentDetails,
	}, r.TransactionsTotal, r.TransactionCount)
}

type accountFields struct {
	name, kind, institution, notes string
	currency                       money.Currency
	opening                        decimal.Decimal
	openingDate                    time.Time
	details                        []byte // nil: keep what is saved
}

func parseAccount(in FinanceAccountInput) (accountFields, error) {
	var f accountFields
	f.name = strings.TrimSpace(in.Name)
	if f.name == "" {
		return f, invalid("body.name", "Give the account a name, for example \"Business current account\".")
	}
	f.kind = strings.TrimSpace(in.Kind)
	if !accountKinds[f.kind] {
		return f, invalid("body.kind", "Pick an account type: bank, wallet, cash or card.")
	}
	c, err := lookupCurrency("body.currency", in.Currency)
	if err != nil {
		return f, err
	}
	f.currency = c
	f.opening = decimal.Zero
	if strings.TrimSpace(in.OpeningBalance) != "" {
		if f.opening, err = parseSigned(c, "body.openingBalance", in.OpeningBalance); err != nil {
			return f, err
		}
	}
	if f.openingDate, err = parseDate("body.openingDate", in.OpeningDate); err != nil {
		return f, err
	}
	f.institution, f.notes = strings.TrimSpace(in.Institution), strings.TrimSpace(in.Notes)
	if in.PaymentDetails != nil {
		if len(*in.PaymentDetails) > business.MaxPaymentDetails {
			return f, invalid("body.paymentDetails", "Use at most %d payment detail rows.", business.MaxPaymentDetails)
		}
		lines := make([]business.PaymentLine, 0, len(*in.PaymentDetails))
		for i, l := range *in.PaymentDetails {
			l.Label, l.Value = strings.TrimSpace(l.Label), strings.TrimSpace(l.Value)
			if l.Label == "" || l.Value == "" {
				return f, invalid(fmt.Sprintf("body.paymentDetails[%d]", i), "Fill in both the label and the value, or remove the row.")
			}
			lines = append(lines, l)
		}
		f.details, _ = json.Marshal(lines) // plain strings: cannot fail
	}
	return f, nil
}

func orEmpty(raw []byte) []byte {
	if len(raw) == 0 {
		return []byte("[]")
	}
	return raw
}

// CreateAccount adds an account.
func (s *Service) CreateAccount(ctx context.Context, in FinanceAccountInput) (FinanceAccount, error) {
	f, err := parseAccount(in)
	if err != nil {
		return FinanceAccount{}, err
	}
	var out FinanceAccount
	err = s.inTx(ctx, false, func(q *dbq.Queries) error {
		a, err := q.FinanceCreateAccount(ctx, dbq.FinanceCreateAccountParams{
			Name: f.name, Kind: f.kind, Currency: f.currency.Code, Institution: f.institution,
			OpeningBalance: f.opening, OpeningDate: f.openingDate, Notes: f.notes, PaymentDetails: orEmpty(f.details),
		})
		if err != nil {
			return err
		}
		out = toAccount(a, decimal.Zero, 0)
		return audit(ctx, q, "account.created", "financial_account", a.ID, map[string]any{
			"name": a.Name, "currency": f.currency.Code, "openingBalance": out.OpeningBalance, "openingDate": out.OpeningDate,
		})
	})
	return out, err
}

// GetAccount returns an account with its balance.
func (s *Service) GetAccount(ctx context.Context, id uuid.UUID) (FinanceAccount, error) {
	return getAccount(ctx, dbq.New(s.pool), id)
}

func getAccount(ctx context.Context, q *dbq.Queries, id uuid.UUID) (FinanceAccount, error) {
	r, err := q.FinanceGetAccount(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return FinanceAccount{}, notFound("Account not found. It may have been removed.")
	}
	if err != nil {
		return FinanceAccount{}, err
	}
	return accountFromRow(r), nil
}

// AccountFilter selects accounts.
type AccountFilter struct {
	IncludeArchived bool
	Cursor          string
	Limit           int
}

// ListAccounts returns accounts by name with their balances.
func (s *Service) ListAccounts(ctx context.Context, f AccountFilter) (FinanceAccountPage, error) {
	limit := pageLimit(f.Limit)
	p := dbq.FinanceListAccountsParams{IncludeArchived: f.IncludeArchived, RowLimit: int32(limit + 1)} //nolint:gosec // at most 201
	if f.Cursor != "" {
		name, id, err := decodeNameCursor(f.Cursor)
		if err != nil {
			return FinanceAccountPage{}, invalid("query.cursor", "This page link has expired. Start again from the first page.")
		}
		p.CursorName, p.CursorID = &name, &id
	}
	rows, err := dbq.New(s.pool).FinanceListAccounts(ctx, p)
	if err != nil {
		return FinanceAccountPage{}, err
	}
	out := FinanceAccountPage{Items: make([]FinanceAccount, 0, len(rows))}
	for i, r := range rows {
		if i == limit {
			last := rows[limit-1]
			out.NextCursor = encodeNameCursor(strings.ToLower(last.Name), last.ID)
			break
		}
		out.Items = append(out.Items, accountFromRow(dbq.FinanceGetAccountRow(r)))
	}
	return out, nil
}

// UpdateAccount edits an account. The currency can change only while the
// account has no transactions, and the opening date can't move past its first
// transaction.
func (s *Service) UpdateAccount(ctx context.Context, id uuid.UUID, in FinanceAccountInput) (FinanceAccount, error) {
	f, err := parseAccount(in)
	if err != nil {
		return FinanceAccount{}, err
	}
	var out FinanceAccount
	err = s.inTx(ctx, false, func(q *dbq.Queries) error {
		cur, err := q.FinanceLockAccount(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return notFound("Account not found. It may have been removed.")
		}
		if err != nil {
			return err
		}
		stats, err := q.FinanceAccountTransactionStats(ctx, id)
		if err != nil {
			return err
		}
		if strings.TrimSpace(cur.Currency) != f.currency.Code && stats.Total > 0 {
			return invalid("body.currency", "This account already has transactions in %s, so its currency can't change. Add a new account for %s instead.", strings.TrimSpace(cur.Currency), f.currency.Code)
		}
		if stats.Total > 0 && f.openingDate.After(stats.FirstOn) {
			return invalid("body.openingDate", "The first transaction is on %s. Pick that date or earlier.", formatDate(stats.FirstOn))
		}
		details := f.details
		if details == nil {
			details = cur.PaymentDetails
		}
		a, err := q.FinanceUpdateAccount(ctx, dbq.FinanceUpdateAccountParams{
			ID: id, Name: f.name, Kind: f.kind, Currency: f.currency.Code, Institution: f.institution,
			OpeningBalance: f.opening, OpeningDate: f.openingDate, Notes: f.notes, PaymentDetails: orEmpty(details),
		})
		if err != nil {
			return err
		}
		c := currencyOf(cur.Currency)
		if err := audit(ctx, q, "account.updated", "financial_account", id, map[string]any{
			"before": map[string]any{"name": cur.Name, "currency": c.Code, "openingBalance": amountString(c, cur.OpeningBalance), "openingDate": dateString(cur.OpeningDate)},
			"after":  map[string]any{"name": a.Name, "currency": f.currency.Code, "openingBalance": amountString(f.currency, a.OpeningBalance), "openingDate": dateString(a.OpeningDate)},
		}); err != nil {
			return err
		}
		out, err = getAccount(ctx, q, id)
		return err
	})
	return out, err
}

// SetArchived archives or unarchives an account. Archived accounts keep their
// history but take no new transactions.
func (s *Service) SetArchived(ctx context.Context, id uuid.UUID, archived bool) (FinanceAccount, error) {
	var out FinanceAccount
	err := s.inTx(ctx, false, func(q *dbq.Queries) error {
		if _, err := q.FinanceLockAccount(ctx, id); errors.Is(err, pgx.ErrNoRows) {
			return notFound("Account not found. It may have been removed.")
		} else if err != nil {
			return err
		}
		if _, err := q.FinanceSetAccountArchived(ctx, dbq.FinanceSetAccountArchivedParams{ID: id, Archived: archived}); err != nil {
			return err
		}
		action := "account.unarchived"
		if archived {
			action = "account.archived"
		}
		if err := audit(ctx, q, action, "financial_account", id, map[string]any{}); err != nil {
			return err
		}
		var err error
		out, err = getAccount(ctx, q, id)
		return err
	})
	return out, err
}

// openAccount shares an account row for a new transaction and checks it can take one on date.
func openAccount(ctx context.Context, q *dbq.Queries, id uuid.UUID, field, dateField string, on time.Time) (dbq.FinancialAccount, money.Currency, error) {
	a, err := q.FinanceShareAccount(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return a, money.Currency{}, invalid(field, "Account not found. Pick an existing account.")
	}
	if err != nil {
		return a, money.Currency{}, err
	}
	if a.ArchivedAt != nil {
		return a, money.Currency{}, conflict("%s is archived. Unarchive it before adding money to or taking money from it.", a.Name)
	}
	if on.Before(a.OpeningDate) {
		return a, money.Currency{}, invalid(dateField, "%s opens on %s. Use that date or later, or move the account's opening date.", a.Name, formatDate(a.OpeningDate))
	}
	return a, currencyOf(a.Currency), nil
}
