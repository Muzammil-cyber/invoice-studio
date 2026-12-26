package finance

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"invoice-studio/api/internal/db/dbq"
	"invoice-studio/api/internal/money"
)

// Reconciliation checks the books against the bank statement (see
// docs/financial-rules.md, "Bank statements and reconciliation"):
//
//   - An imported statement row with a record already in the books (a settlement,
//     transfer, conversion, fee or a hand-entered transaction) is matched to it: the
//     imported copy is voided and points at the record, so the money counts once,
//     and the record is marked reconciled.
//   - An imported withdrawal can be matched to an expense: the expense is linked to
//     it and the row is marked reconciled (it stays: it is the money that left).
//   - An imported row with nothing in the books is confirmed as it is.
//   - A transaction recorded in the app can be marked reconciled by hand.
//
// Suggestions are only suggestions: nothing is matched until the owner confirms it.

// ReconWindowDays is how far apart (in days) a statement row and a record may be
// and still be suggested as the same money.
const ReconWindowDays = 5

// ReconSuggestion is a record in the books that may be the same money as an
// imported statement row.
type ReconSuggestion struct {
	TargetType     string    `json:"targetType" enum:"transaction,expense"`
	TargetID       uuid.UUID `json:"targetId"`
	Kind           string    `json:"kind" enum:"settlement,transfer,conversion,fee,deposit,withdrawal,adjustment,expense"`
	Label          string    `json:"label"`
	Date           string    `json:"date" format:"date"`
	Amount         string    `json:"amount" doc:"The amount compared, signed, in the account's currency"`
	IncludesFees   bool      `json:"includesFees" doc:"The amount compared is the transaction plus the fees charged on it, as statements often show them as one row"`
	Difference     string    `json:"difference" doc:"Imported amount − compared amount; 0 for an exact match"`
	DaysApart      int       `json:"daysApart"`
	ReferenceMatch bool      `json:"referenceMatch" doc:"The statement's reference or description mentions the record's reference"`
	Score          int       `json:"score" doc:"0–100; higher is a closer match"`
}

// ReconItem is a transaction that is not reconciled yet.
type ReconItem struct {
	FinanceTransaction
	FeesTotal    string            `json:"feesTotal" doc:"Fees charged on this transaction (negative), not voided"`
	NetAmount    string            `json:"netAmount" doc:"amount + feesTotal: what a statement often shows as one row"`
	SettlementID *uuid.UUID        `json:"settlementId,omitempty"`
	ExpenseID    *uuid.UUID        `json:"expenseId,omitempty" doc:"The expense this transaction paid"`
	Suggestions  []ReconSuggestion `json:"suggestions" doc:"Imported rows only: records that may be the same money, best first"`
}

// ReconOverview is an account's reconciliation on a date.
type ReconOverview struct {
	AccountID              uuid.UUID   `json:"accountId"`
	AccountName            string      `json:"accountName"`
	Currency               string      `json:"currency"`
	AsOf                   string      `json:"asOf" format:"date"`
	Tolerance              string      `json:"tolerance" doc:"Largest difference suggestions allow (fees taken on the way); 0 is exact"`
	OpeningBalance         string      `json:"openingBalance"`
	BookBalance            string      `json:"bookBalance" doc:"Opening balance + every transaction not voided, up to asOf"`
	ReconciledBalance      string      `json:"reconciledBalance" doc:"Opening balance + reconciled transactions not voided, up to asOf"`
	StatementBalance       string      `json:"statementBalance,omitempty" doc:"The bank's balance on asOf: entered, or the last imported row's balance"`
	StatementBalanceSource string      `json:"statementBalanceSource" enum:"entered,statement,none"`
	StatementBalanceDate   string      `json:"statementBalanceDate,omitempty" format:"date" doc:"For a balance taken from the statement: the date of that row"`
	Difference             string      `json:"difference,omitempty" doc:"Statement balance − book balance; 0 means they agree"`
	Balanced               bool        `json:"balanced" doc:"A statement balance is known and equals the book balance"`
	Unreconciled           []ReconItem `json:"unreconciled" doc:"Transactions up to asOf not reconciled yet, newest first"`
	UnreconciledCount      int         `json:"unreconciledCount"`
	ImportedToReview       int         `json:"importedToReview" doc:"Imported rows not reconciled yet"`
	Truncated              bool        `json:"truncated" doc:"More than 500 transactions are unreconciled; the oldest are left out"`
}

// ReconFilter selects the reconciliation date and options.
type ReconFilter struct {
	AsOf             string // YYYY-MM-DD; default today
	StatementBalance string // the bank's balance on AsOf, if known
	Tolerance        string // largest difference for suggestions; default 0
}

// ReconMatchInput confirms that an imported row is the same money as a record in the books.
type ReconMatchInput struct {
	ImportedTransactionID uuid.UUID `json:"importedTransactionId" doc:"The imported statement row"`
	TargetType            string    `json:"targetType" enum:"transaction,expense"`
	TargetID              uuid.UUID `json:"targetId"`
	IncludeFees           bool      `json:"includeFees,omitempty" doc:"The row covers the transaction and its fees: mark the fees reconciled too"`
}

const maxReconItems = 500

func reconRowTx(r dbq.ReconUnreconciledRow) txRow {
	return txRow{
		ID: r.ID, AccountID: r.AccountID, Kind: r.Kind, OccurredOn: r.OccurredOn, Amount: r.Amount, Description: r.Description,
		Counterparty: r.Counterparty, Category: r.Category, PaymentID: r.PaymentID, TransferID: r.TransferID,
		ConversionID: r.ConversionID, RelatedTransactionID: r.RelatedTransactionID, VoidedAt: r.VoidedAt, VoidReason: r.VoidReason,
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt, Source: r.Source, BankImportID: r.BankImportID, RawRow: r.RawRow,
		Reference: r.Reference, StatementBalance: r.StatementBalance, ReconciledAt: r.ReconciledAt,
		MatchedTransactionID: r.MatchedTransactionID, AccountName: r.AccountName, AccountCurrency: r.AccountCurrency,
	}
}

// Reconciliation returns an account's unreconciled transactions on a date, with
// suggested matches for imported rows, and the statement vs book balance check.
func (s *Service) Reconciliation(ctx context.Context, accountID uuid.UUID, f ReconFilter) (ReconOverview, error) {
	q := dbq.New(s.pool)
	acct, err := q.FinanceGetAccount(ctx, accountID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ReconOverview{}, notFound("Account not found. It may have been removed.")
	}
	if err != nil {
		return ReconOverview{}, err
	}
	c := currencyOf(acct.Currency)
	asOf := s.fx.Today()
	if strings.TrimSpace(f.AsOf) != "" {
		if asOf, err = parseDate("query.asOf", f.AsOf); err != nil {
			return ReconOverview{}, err
		}
	}
	tol := decimal.Zero
	if strings.TrimSpace(f.Tolerance) != "" {
		if tol, err = parseSigned(c, "query.tolerance", f.Tolerance); err != nil {
			return ReconOverview{}, err
		}
		if tol.IsNegative() {
			return ReconOverview{}, invalid("query.tolerance", "Enter the tolerance as a positive amount, or 0 for exact matches.")
		}
	}
	out := ReconOverview{
		AccountID: acct.ID, AccountName: acct.Name, Currency: c.Code, AsOf: dateString(asOf), Tolerance: amountString(c, tol),
		StatementBalanceSource: "none", Unreconciled: []ReconItem{},
	}
	bal, err := q.ReconBalances(ctx, dbq.ReconBalancesParams{AsOf: asOf, AccountID: accountID})
	if err != nil {
		return out, err
	}
	book := money.Balance(c, bal.OpeningBalance, bal.BookTotal)
	out.OpeningBalance = amountString(c, bal.OpeningBalance)
	out.BookBalance = amountString(c, book)
	out.ReconciledBalance = amountString(c, money.Balance(c, bal.OpeningBalance, bal.ReconciledTotal))

	var stmt *decimal.Decimal
	if strings.TrimSpace(f.StatementBalance) != "" {
		v, err := parseSigned(c, "query.statementBalance", cleanNumber(f.StatementBalance))
		if err != nil {
			return out, err
		}
		stmt = &v
		out.StatementBalanceSource = "entered"
	} else {
		sb, err := q.ReconStatementBalance(ctx, dbq.ReconStatementBalanceParams{AccountID: accountID, AsOf: asOf})
		switch {
		case err == nil:
			stmt = &sb.Balance
			out.StatementBalanceSource = "statement"
			out.StatementBalanceDate = dateString(sb.OccurredOn)
		case !errors.Is(err, pgx.ErrNoRows):
			return out, err
		}
	}
	if stmt != nil {
		diff := c.Round(stmt.Sub(book))
		out.StatementBalance = amountString(c, *stmt)
		out.Difference = amountString(c, diff)
		out.Balanced = diff.IsZero()
	}

	rows, err := q.ReconUnreconciled(ctx, dbq.ReconUnreconciledParams{AccountID: accountID, ToDate: asOf.AddDate(0, 0, ReconWindowDays)})
	if err != nil {
		return out, err
	}
	var candidates []dbq.ReconUnreconciledRow
	var imported []int
	minDate, maxDate := asOf, asOf
	for _, r := range rows {
		if r.Source != "import" {
			candidates = append(candidates, r)
		}
		if r.OccurredOn.After(asOf) {
			continue
		}
		out.UnreconciledCount++
		if r.Source == "import" {
			out.ImportedToReview++
		}
		if len(out.Unreconciled) >= maxReconItems {
			out.Truncated = true
			continue
		}
		item := ReconItem{
			FinanceTransaction: toTransaction(reconRowTx(r)), FeesTotal: amountString(c, r.FeesTotal),
			NetAmount: amountString(c, r.Amount.Add(r.FeesTotal)), SettlementID: r.SettlementID, ExpenseID: r.ExpenseID,
			Suggestions: []ReconSuggestion{},
		}
		out.Unreconciled = append(out.Unreconciled, item)
		if r.Source == "import" {
			imported = append(imported, len(out.Unreconciled)-1)
			if r.OccurredOn.Before(minDate) {
				minDate = r.OccurredOn
			}
		}
	}
	if len(imported) == 0 {
		return out, nil
	}
	expenses, err := q.ReconExpenseCandidates(ctx, dbq.ReconExpenseCandidatesParams{
		Currency: c.Code, FromDate: minDate.AddDate(0, 0, -ReconWindowDays), ToDate: maxDate.AddDate(0, 0, ReconWindowDays),
	})
	if err != nil {
		return out, err
	}
	byID := map[uuid.UUID]dbq.ReconUnreconciledRow{}
	for _, r := range rows {
		byID[r.ID] = r
	}
	for _, i := range imported {
		item := &out.Unreconciled[i]
		item.Suggestions = suggest(c, byID[item.ID], candidates, expenses, tol)
	}
	return out, nil
}

func daysApart(a, b time.Time) int {
	d := int(a.Sub(b).Hours() / 24)
	if d < 0 {
		d = -d
	}
	return d
}

func lowerHas(haystack, needle string) bool {
	needle = strings.ToLower(strings.TrimSpace(needle))
	return len(needle) >= 3 && strings.Contains(strings.ToLower(haystack), needle)
}

// suggest ranks records that may be the same money as an imported row.
func suggest(c money.Currency, imp dbq.ReconUnreconciledRow, txs []dbq.ReconUnreconciledRow, expenses []dbq.ReconExpenseCandidatesRow, tol decimal.Decimal) []ReconSuggestion {
	var out []ReconSuggestion
	score := func(diff decimal.Decimal, days int, ref bool) int {
		s := 60
		if !diff.IsZero() {
			// Within tolerance but not exact: 20–59 depending on how close.
			s = 20 + int(decimal.NewFromInt(39).Mul(tol.Sub(diff.Abs())).Div(tol).IntPart())
		}
		s += max(0, 25-5*days)
		if ref {
			s += 15
		}
		return min(s, 100)
	}
	impText := imp.Description + " " + imp.Reference
	for _, t := range txs {
		days := daysApart(imp.OccurredOn, t.OccurredOn)
		if days > ReconWindowDays {
			continue
		}
		type option struct {
			amount decimal.Decimal
			fees   bool
		}
		opts := []option{{t.Amount, false}}
		if t.FeeCount > 0 {
			opts = append(opts, option{t.Amount.Add(t.FeesTotal), true})
		}
		best := -1
		var bestDiff decimal.Decimal
		for i, o := range opts {
			if o.amount.Sign() != imp.Amount.Sign() {
				continue
			}
			diff := imp.Amount.Sub(o.amount)
			if diff.Abs().GreaterThan(tol) {
				continue
			}
			if best < 0 || diff.Abs().LessThan(bestDiff.Abs()) {
				best, bestDiff = i, diff
			}
		}
		if best < 0 {
			continue
		}
		ref := (imp.Reference != "" && (lowerHas(t.Description+" "+t.Counterparty+" "+t.PaymentReference+" "+t.Reference, imp.Reference))) ||
			lowerHas(impText, t.PaymentReference)
		kind := t.Kind
		switch {
		case t.TransferID != nil && t.Kind != "fee":
			kind = "transfer"
		case t.ConversionID != nil && t.Kind != "fee":
			kind = "conversion"
		case t.PaymentID != nil && t.Kind == "deposit":
			kind = "settlement"
		}
		label := t.Description
		if label == "" {
			label = transactionKindLabel(t.Kind)
		}
		out = append(out, ReconSuggestion{
			TargetType: "transaction", TargetID: t.ID, Kind: kind, Label: label, Date: dateString(t.OccurredOn),
			Amount: amountString(c, opts[best].amount), IncludesFees: opts[best].fees, Difference: amountString(c, bestDiff),
			DaysApart: days, ReferenceMatch: ref, Score: score(bestDiff, days, ref),
		})
	}
	if imp.Amount.IsNegative() {
		for _, e := range expenses {
			days := daysApart(imp.OccurredOn, e.ExpenseDate)
			if days > ReconWindowDays {
				continue
			}
			diff := imp.Amount.Add(e.Amount) // imported is negative, the expense positive
			if diff.Abs().GreaterThan(tol) {
				continue
			}
			label := strings.TrimSpace(e.Vendor)
			if label == "" {
				label = e.Description
			}
			if e.Category != "" {
				label += " (" + e.Category + ")"
			}
			ref := lowerHas(impText, e.Vendor)
			out = append(out, ReconSuggestion{
				TargetType: "expense", TargetID: e.ID, Kind: "expense", Label: "Expense: " + label, Date: dateString(e.ExpenseDate),
				Amount: amountString(c, e.Amount.Neg()), Difference: amountString(c, diff), DaysApart: days,
				ReferenceMatch: ref, Score: score(diff, days, ref),
			})
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		return out[i].DaysApart < out[j].DaysApart
	})
	if len(out) > 5 {
		out = out[:5]
	}
	if out == nil {
		out = []ReconSuggestion{}
	}
	return out
}

func transactionKindLabel(kind string) string {
	switch kind {
	case "deposit":
		return "Deposit"
	case "withdrawal":
		return "Withdrawal"
	case "fee":
		return "Fee"
	case "adjustment":
		return "Adjustment"
	case "transfer":
		return "Transfer"
	case "conversion":
		return "Conversion"
	}
	return kind
}

// lockTx locks a transaction for a reconciliation change.
func lockTx(ctx context.Context, q *dbq.Queries, id uuid.UUID, field string) (dbq.Transaction, error) {
	t, err := q.FinanceLockTransaction(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		if field != "" {
			return t, invalid(field, "Transaction not found. It may have been removed.")
		}
		return t, notFound("Transaction not found. It may have been removed.")
	}
	return t, err
}

// Match confirms that an imported statement row is the same money as a record in
// the books. Nothing is ever matched without this confirmation.
func (s *Service) Match(ctx context.Context, in ReconMatchInput) (FinanceTransaction, error) {
	var out FinanceTransaction
	err := s.inTx(ctx, false, func(q *dbq.Queries) error {
		imp, err := lockTx(ctx, q, in.ImportedTransactionID, "body.importedTransactionId")
		if err != nil {
			return err
		}
		switch {
		case imp.Source != "import":
			return invalid("body.importedTransactionId", "Only imported statement rows can be matched. Mark a transaction you recorded as reconciled instead.")
		case imp.VoidedAt != nil:
			return conflict("This statement row is voided or already matched, so it can't be matched again.")
		case imp.ReconciledAt != nil:
			return conflict("This statement row is already reconciled. Undo that first to match it with something else.")
		}
		c, err := accountCurrency(ctx, q, imp.AccountID)
		if err != nil {
			return err
		}
		switch in.TargetType {
		case "transaction":
			if err := matchTransaction(ctx, q, c, imp, in); err != nil {
				return err
			}
		case "expense":
			if err := matchExpense(ctx, q, c, imp, in.TargetID); err != nil {
				return err
			}
		default:
			return invalid("body.targetType", "Pick what the row is: a transaction or an expense.")
		}
		out, err = getTransaction(ctx, q, imp.ID)
		return err
	})
	return out, err
}

func accountCurrency(ctx context.Context, q *dbq.Queries, id uuid.UUID) (money.Currency, error) {
	a, err := q.FinanceShareAccount(ctx, id)
	if err != nil {
		return money.Currency{}, err
	}
	return currencyOf(a.Currency), nil
}

func matchTransaction(ctx context.Context, q *dbq.Queries, c money.Currency, imp dbq.Transaction, in ReconMatchInput) error {
	tgt, err := lockTx(ctx, q, in.TargetID, "body.targetId")
	if err != nil {
		return err
	}
	switch {
	case tgt.ID == imp.ID || tgt.Source == "import":
		return invalid("body.targetId", "Match the statement row with a record you recorded in the app, not with another imported row.")
	case tgt.AccountID != imp.AccountID:
		return invalid("body.targetId", "That transaction is on another account. Match rows with records on the same account.")
	case tgt.VoidedAt != nil:
		return conflict("That transaction is voided, so it can't be matched.")
	case tgt.ReconciledAt != nil:
		return conflict("That transaction is already reconciled. Undo that first to match it with this row.")
	}
	ids := []uuid.UUID{tgt.ID}
	compared := tgt.Amount
	if in.IncludeFees {
		fees, err := q.ReconFeesOf(ctx, &tgt.ID)
		if err != nil {
			return err
		}
		for _, f := range fees {
			if f.ReconciledAt == nil {
				ids = append(ids, f.ID)
			}
			compared = compared.Add(f.Amount)
		}
	}
	if compared.Sign() != imp.Amount.Sign() {
		return invalid("body.targetId", "The statement row is money %s and that record is money %s, so they can't be the same.", direction(imp.Amount), direction(compared))
	}
	label := tgt.Description
	if label == "" {
		label = transactionKindLabel(tgt.Kind)
	}
	if err := q.ReconMatchImported(ctx, dbq.ReconMatchImportedParams{
		ID: imp.ID, TargetID: &tgt.ID, Reason: "Reconciled with " + label + " on " + formatDate(tgt.OccurredOn),
	}); err != nil {
		return err
	}
	if err := q.ReconMarkReconciled(ctx, ids); err != nil {
		return err
	}
	return audit(ctx, q, "reconciliation.matched", "transaction", imp.ID, map[string]any{
		"targetType": "transaction", "targetId": tgt.ID, "includeFees": in.IncludeFees, "reconciledIds": ids,
		"importedAmount": amountString(c, imp.Amount), "comparedAmount": amountString(c, compared),
		"difference": amountString(c, imp.Amount.Sub(compared)),
	})
}

func direction(d decimal.Decimal) string {
	if d.IsNegative() {
		return "out"
	}
	return "in"
}

func matchExpense(ctx context.Context, q *dbq.Queries, c money.Currency, imp dbq.Transaction, expenseID uuid.UUID) error {
	if !imp.Amount.IsNegative() {
		return invalid("body.targetType", "Only money out can pay an expense.")
	}
	e, err := q.ExpenseGetForUpdate(ctx, expenseID)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && e.ArchivedAt != nil) {
		return invalid("body.targetId", "Expense not found. It may have been deleted.")
	}
	if err != nil {
		return err
	}
	if e.TransactionID != nil {
		return conflict("That expense is already linked to a transaction. Unlink it first.")
	}
	if _, err := q.ReconLinkExpense(ctx, dbq.ReconLinkExpenseParams{ID: e.ID, TransactionID: &imp.ID}); err != nil {
		return err
	}
	if err := q.ReconMarkReconciled(ctx, []uuid.UUID{imp.ID}); err != nil {
		return err
	}
	if err := audit(ctx, q, "expense.transaction_linked", "expense", e.ID, map[string]any{"transactionId": imp.ID}); err != nil {
		return err
	}
	ec := currencyOf(e.Currency)
	return audit(ctx, q, "reconciliation.matched", "transaction", imp.ID, map[string]any{
		"targetType": "expense", "targetId": e.ID, "importedAmount": amountString(c, imp.Amount),
		"expenseAmount": amountString(ec, e.Amount), "expenseCurrency": ec.Code,
	})
}

// Reconcile marks a transaction as checked against the statement: an imported
// row with nothing in the books, or a transaction recorded in the app.
func (s *Service) Reconcile(ctx context.Context, id uuid.UUID) (FinanceTransaction, error) {
	var out FinanceTransaction
	err := s.inTx(ctx, false, func(q *dbq.Queries) error {
		t, err := lockTx(ctx, q, id, "")
		if err != nil {
			return err
		}
		if t.VoidedAt != nil {
			return conflict("This transaction is voided, so it can't be reconciled.")
		}
		if t.ReconciledAt != nil {
			return conflict("This transaction is already reconciled.")
		}
		if err := q.ReconMarkReconciled(ctx, []uuid.UUID{id}); err != nil {
			return err
		}
		if err := audit(ctx, q, "reconciliation.confirmed", "transaction", id, map[string]any{"source": t.Source, "accountId": t.AccountID}); err != nil {
			return err
		}
		out, err = getTransaction(ctx, q, id)
		return err
	})
	return out, err
}

// Unreconcile undoes a reconciliation. For a matched pair (either side) the
// imported row is restored and the record is no longer reconciled.
func (s *Service) Unreconcile(ctx context.Context, id uuid.UUID) (FinanceTransaction, error) {
	var out FinanceTransaction
	err := s.inTx(ctx, false, func(q *dbq.Queries) error {
		t, err := lockTx(ctx, q, id, "")
		if err != nil {
			return err
		}
		if t.MatchedTransactionID != nil {
			if err := unmatch(ctx, q, t, "Undone by the owner"); err != nil {
				return err
			}
		} else {
			matched, err := q.ReconImportsMatchedTo(ctx, []uuid.UUID{id})
			if err != nil {
				return err
			}
			for _, m := range matched {
				if err := unmatch(ctx, q, m, "Undone by the owner"); err != nil {
					return err
				}
			}
			if len(matched) == 0 {
				if t.ReconciledAt == nil {
					return conflict("This transaction isn't reconciled.")
				}
				if err := q.ReconClearReconciled(ctx, []uuid.UUID{id}); err != nil {
					return err
				}
				if err := audit(ctx, q, "reconciliation.undone", "transaction", id, map[string]any{}); err != nil {
					return err
				}
			}
		}
		out, err = getTransaction(ctx, q, id)
		return err
	})
	return out, err
}

// unmatch restores an imported row that was matched to a record and clears the
// record's reconciliation (and that of its fees that weren't matched to rows of their own).
func unmatch(ctx context.Context, q *dbq.Queries, imp dbq.Transaction, reason string) error {
	target := *imp.MatchedTransactionID
	if err := q.ReconUnmatchImported(ctx, imp.ID); err != nil {
		return err
	}
	clear := []uuid.UUID{target}
	fees, err := q.ReconFeesOf(ctx, &target)
	if err != nil {
		return err
	}
	for _, f := range fees {
		own, err := q.ReconImportsMatchedTo(ctx, []uuid.UUID{f.ID})
		if err != nil {
			return err
		}
		if len(own) == 0 {
			clear = append(clear, f.ID)
		}
	}
	if err := q.ReconClearReconciled(ctx, clear); err != nil {
		return err
	}
	return audit(ctx, q, "reconciliation.unmatched", "transaction", imp.ID, map[string]any{"matchedTransactionId": target, "reason": reason})
}

// voidTransactions voids the given transactions (those not voided yet) and undoes
// what pointed at them, each with its own audit entry: imported statement rows
// matched to one of them are restored (the money is still on the statement), and
// expenses paid by one of them are unlinked.
func voidTransactions(ctx context.Context, q *dbq.Queries, ids []uuid.UUID, reason string) error {
	if len(ids) == 0 {
		return nil
	}
	if err := q.FinanceVoidTransactions(ctx, dbq.FinanceVoidTransactionsParams{Ids: ids, Reason: reason}); err != nil {
		return err
	}
	matched, err := q.ReconImportsMatchedTo(ctx, ids)
	if err != nil {
		return err
	}
	for _, m := range matched {
		if m.VoidedAt == nil {
			continue
		}
		if err := q.ReconUnmatchImported(ctx, m.ID); err != nil {
			return err
		}
		if err := audit(ctx, q, "reconciliation.unmatched", "transaction", m.ID, map[string]any{
			"matchedTransactionId": m.MatchedTransactionID, "reason": "The record it was reconciled with was voided; the statement row counts again",
		}); err != nil {
			return err
		}
	}
	unlinked, err := q.ReconUnlinkExpenses(ctx, ids)
	if err != nil {
		return err
	}
	for _, e := range unlinked {
		if err := audit(ctx, q, "expense.transaction_unlinked", "expense", e.ID, map[string]any{
			"transactionId": e.TransactionID, "reason": "The transaction was voided",
		}); err != nil {
			return err
		}
	}
	return nil
}

// voidSettlementTx voids a locked settlement, its deposit and fee transactions and
// its FX difference, with an audit entry.
func voidSettlementTx(ctx context.Context, q *dbq.Queries, st dbq.PaymentSettlement, reason string, extra map[string]any) error {
	ids := []uuid.UUID{st.DepositTransactionID}
	if st.FeeTransactionID != nil {
		ids = append(ids, *st.FeeTransactionID)
	}
	if err := voidTransactions(ctx, q, ids, reason); err != nil {
		return err
	}
	if err := q.FinanceVoidFxDifferences(ctx, st.ID); err != nil {
		return err
	}
	if err := q.FinanceVoidSettlement(ctx, dbq.FinanceVoidSettlementParams{ID: st.ID, VoidReason: reason}); err != nil {
		return err
	}
	data := map[string]any{"reason": reason, "paymentId": st.PaymentID, "voidedTransactions": ids}
	for k, v := range extra {
		data[k] = v
	}
	return audit(ctx, q, "payment.settlement_voided", "payment_settlement", st.ID, data)
}

// VoidPaymentSettlements voids every settlement of a payment that is being voided,
// with their transactions and FX differences, inside the caller's transaction (q).
// It returns how many settlements were voided.
func VoidPaymentSettlements(ctx context.Context, q *dbq.Queries, paymentID uuid.UUID, reason string) (int, error) {
	sts, err := q.ReconLockPaymentSettlements(ctx, paymentID)
	if err != nil {
		return 0, err
	}
	for _, st := range sts {
		if err := voidSettlementTx(ctx, q, st, reason, map[string]any{"cause": "payment.voided"}); err != nil {
			return 0, err
		}
	}
	return len(sts), nil
}

// BankImportRawRow is a statement row exactly as it was in the file.
type BankImportRawRow struct {
	Row     int      `json:"row" doc:"Data row number in the file: 1 is the first row below the header"`
	Headers []string `json:"headers"`
	Values  []string `json:"values"`
}

func addReconDetail(ctx context.Context, q *dbq.Queries, out *FinanceTransactionDetail) error {
	r, err := q.FinanceGetTransaction(ctx, out.ID)
	if err != nil {
		return err
	}
	if len(r.RawRow) > 0 {
		var raw BankImportRawRow
		if err := json.Unmarshal(r.RawRow, &raw); err == nil {
			out.RawRow = &raw
		}
	}
	eid, err := q.ReconExpenseForTransaction(ctx, &out.ID)
	switch {
	case err == nil:
		out.ExpenseID = &eid
	case !errors.Is(err, pgx.ErrNoRows):
		return err
	}
	matched, err := q.ReconImportsMatchedTo(ctx, []uuid.UUID{out.ID})
	if err != nil {
		return err
	}
	for _, m := range matched {
		t, err := getTransaction(ctx, q, m.ID)
		if err != nil {
			return err
		}
		out.MatchedBy = append(out.MatchedBy, t)
	}
	return nil
}
