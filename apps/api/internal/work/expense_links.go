package work

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"invoice-studio/api/internal/db/dbq"
)

// An expense can be linked to the account transaction that paid it (money out of
// one of the owner's accounts), and an expense can be made from such a
// transaction. The expense keeps its own amount and currency: a card in one
// currency may pay a bill in another. Voiding the transaction unlinks it.

// ExpensePayment is the account transaction that paid an expense.
type ExpensePayment struct {
	TransactionID string `json:"transactionId" format:"uuid"`
	AccountID     string `json:"accountId" format:"uuid"`
	AccountName   string `json:"accountName"`
	Date          string `json:"date" format:"date"`
	Amount        string `json:"amount" doc:"Signed (money out is negative), in the account's currency"`
	Currency      string `json:"currency"`
	Voided        bool   `json:"voided"`
}

// ExpenseLinkInput links an expense to the transaction that paid it.
type ExpenseLinkInput struct {
	TransactionID string `json:"transactionId" format:"uuid" doc:"Money out of one of your accounts"`
}

// ExpenseFromTransactionInput makes an expense from money that left an account.
// Its date, amount and currency come from the transaction.
type ExpenseFromTransactionInput struct {
	Category    string `json:"category,omitempty" maxLength:"100" example:"Software"`
	Vendor      string `json:"vendor,omitempty" maxLength:"200" doc:"Defaults to the transaction's counterparty"`
	Description string `json:"description,omitempty" maxLength:"500" doc:"Defaults to the transaction's description"`
	ClientID    string `json:"clientId,omitempty" format:"uuid"`
	ProjectID   string `json:"projectId,omitempty" format:"uuid"`
	Billable    bool   `json:"billable,omitempty"`
}

// payingTransaction locks a transaction that may pay an expense.
func payingTransaction(ctx context.Context, q *dbq.Queries, id uuid.UUID, loc string, expenseID *uuid.UUID) (dbq.FinanceGetTransactionRow, error) {
	if _, err := q.FinanceLockTransaction(ctx, id); errors.Is(err, pgx.ErrNoRows) {
		return dbq.FinanceGetTransactionRow{}, &ValidationError{Message: "the transaction was not found", Fields: []FieldError{{Location: loc, Message: "no transaction has this id"}}}
	} else if err != nil {
		return dbq.FinanceGetTransactionRow{}, err
	}
	t, err := q.FinanceGetTransaction(ctx, id)
	if err != nil {
		return t, err
	}
	switch {
	case t.VoidedAt != nil:
		return t, conflict("this transaction is voided, so it can't pay an expense")
	case !t.Amount.IsNegative():
		return t, &ValidationError{Message: "only money out can pay an expense", Fields: []FieldError{{Location: loc, Message: "pick a withdrawal, fee or other money out"}}}
	}
	other, err := q.ReconExpenseForTransaction(ctx, &id)
	switch {
	case err == nil && (expenseID == nil || other != *expenseID):
		return t, conflict("this transaction already paid another expense; unlink it there first")
	case err != nil && !errors.Is(err, pgx.ErrNoRows):
		return t, err
	}
	return t, nil
}

// LinkExpenseTransaction records which account transaction paid an expense.
func (s *Service) LinkExpenseTransaction(ctx context.Context, id uuid.UUID, in ExpenseLinkInput) (Expense, error) {
	var fe fieldErrors
	txID := parseOptionalID(&fe, "body.transactionId", in.TransactionID)
	if txID == nil {
		fe.add("body.transactionId", "pick the transaction that paid this expense")
	}
	if err := fe.err("the link has problems"); err != nil {
		return Expense{}, err
	}
	err := s.tx(ctx, func(_ pgx.Tx, q *dbq.Queries) error {
		e, err := q.ExpenseGetForUpdate(ctx, id)
		if err != nil || e.ArchivedAt != nil {
			return notFound("expense", orNoRows(err))
		}
		if e.TransactionID != nil {
			if *e.TransactionID == *txID {
				return nil
			}
			return conflict("this expense is already linked to a transaction; unlink it first")
		}
		if _, err := payingTransaction(ctx, q, *txID, "body.transactionId", &id); err != nil {
			return err
		}
		if _, err := q.ReconLinkExpense(ctx, dbq.ReconLinkExpenseParams{ID: id, TransactionID: txID}); err != nil {
			return err
		}
		return audit(ctx, q, "expense.transaction_linked", "expense", id, map[string]any{"transactionId": txID.String()})
	})
	if err != nil {
		return Expense{}, err
	}
	return s.GetExpense(ctx, id)
}

// UnlinkExpenseTransaction removes the link between an expense and the transaction that paid it.
func (s *Service) UnlinkExpenseTransaction(ctx context.Context, id uuid.UUID) (Expense, error) {
	err := s.tx(ctx, func(_ pgx.Tx, q *dbq.Queries) error {
		e, err := q.ExpenseGetForUpdate(ctx, id)
		if err != nil || e.ArchivedAt != nil {
			return notFound("expense", orNoRows(err))
		}
		if e.TransactionID == nil {
			return conflict("this expense isn't linked to a transaction")
		}
		if _, err := q.ReconLinkExpense(ctx, dbq.ReconLinkExpenseParams{ID: id, TransactionID: nil}); err != nil {
			return err
		}
		return audit(ctx, q, "expense.transaction_unlinked", "expense", id, map[string]any{"transactionId": e.TransactionID.String()})
	})
	if err != nil {
		return Expense{}, err
	}
	return s.GetExpense(ctx, id)
}

// CreateExpenseFromTransaction makes an expense from money that left an account
// and links the two. An imported statement row used this way is reconciled.
func (s *Service) CreateExpenseFromTransaction(ctx context.Context, txID uuid.UUID, in ExpenseFromTransactionInput) (Expense, error) {
	var id uuid.UUID
	err := s.tx(ctx, func(_ pgx.Tx, q *dbq.Queries) error {
		t, err := q.FinanceGetTransaction(ctx, txID)
		if errors.Is(err, pgx.ErrNoRows) {
			return &NotFoundError{What: "transaction"}
		}
		if err != nil {
			return err
		}
		t, err = payingTransaction(ctx, q, txID, "path.id", nil)
		if err != nil {
			return err
		}
		cur := mustCurrency(strings.TrimSpace(t.AccountCurrency))
		vendor, desc := strings.TrimSpace(in.Vendor), strings.TrimSpace(in.Description)
		if vendor == "" {
			vendor = strings.TrimSpace(t.Counterparty)
		}
		if desc == "" {
			desc = strings.TrimSpace(t.Description)
		}
		if vendor == "" && desc == "" {
			desc = "Paid from " + t.AccountName
		}
		f, err := checkExpense(ctx, q, ExpenseInput{
			Date: t.OccurredOn.Format(dateLayout), Amount: t.Amount.Neg().StringFixed(cur.MinorUnits), Currency: cur.Code,
			Category: in.Category, Vendor: truncate(vendor, 200), Description: truncate(desc, 500),
			ClientID: in.ClientID, ProjectID: in.ProjectID, Billable: in.Billable,
		})
		if err != nil {
			return err
		}
		e, err := q.ExpenseCreate(ctx, dbq.ExpenseCreateParams{
			ExpenseDate: f.date, Amount: f.amount, Currency: f.cur, Category: f.category, Vendor: f.vendor,
			Description: f.desc, ClientID: f.clientID, ProjectID: f.projectID, Billable: f.billable,
		})
		if err != nil {
			return err
		}
		id = e.ID
		if _, err := q.ReconLinkExpense(ctx, dbq.ReconLinkExpenseParams{ID: e.ID, TransactionID: &txID}); err != nil {
			return err
		}
		if err := audit(ctx, q, "expense.created", "expense", e.ID, map[string]any{
			"amount": f.amount.String(), "currency": f.cur, "fromTransactionId": txID.String(),
		}); err != nil {
			return err
		}
		if t.Source == "import" && t.ReconciledAt == nil {
			if err := q.ReconMarkReconciled(ctx, []uuid.UUID{txID}); err != nil {
				return err
			}
			return audit(ctx, q, "reconciliation.matched", "transaction", txID, map[string]any{"targetType": "expense", "targetId": e.ID.String(), "created": true})
		}
		return nil
	})
	if err != nil {
		return Expense{}, err
	}
	return s.GetExpense(ctx, id)
}
