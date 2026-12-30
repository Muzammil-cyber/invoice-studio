package invoicing

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"invoice-studio/api/internal/business"
	"invoice-studio/api/internal/clients"
	"invoice-studio/api/internal/templates"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"invoice-studio/api/internal/db/dbq"
	"invoice-studio/api/internal/design"
)

// InvoiceIssueInput is the optional body of an issue request.
type InvoiceIssueInput struct {
	IssueDate string `json:"issueDate,omitempty" format:"date" doc:"Defaults to today. The due date moves with it, keeping the same terms."`
}

// Issue assigns the next number, freezes the business, client and design
// snapshots and makes the invoice immutable, all in one transaction. With an
// idempotency key, a retried request returns the original result instead of
// failing because the invoice is already issued.
func (s *Service) Issue(ctx context.Context, id uuid.UUID, in InvoiceIssueInput, idempotencyKey string) (Invoice, error) {
	scope := "POST /api/v1/invoices/" + id.String() + "/issue"
	reqJSON, _ := json.Marshal(in)
	sum := sha256.Sum256(reqJSON)
	reqHash := hex.EncodeToString(sum[:])

	err := s.tx(ctx, func(q *dbq.Queries) error {
		// The invoice row lock also serialises retries that share a key.
		inv, err := q.GetInvoiceForUpdate(ctx, id)
		if err != nil {
			return notFound(err)
		}
		if idempotencyKey != "" {
			prev, err := q.GetInvoiceIdempotencyKey(ctx, dbq.GetInvoiceIdempotencyKeyParams{Scope: scope, Key: idempotencyKey})
			switch {
			case err == nil:
				if prev.RequestHash != reqHash {
					return &ValidationError{Message: "this Idempotency-Key was already used with a different request; send a new key"}
				}
				return nil // already issued by the earlier request
			case !errors.Is(err, pgx.ErrNoRows):
				return err
			}
		}
		if inv.Status != "draft" {
			return conflict("this invoice is already %s", inv.Status)
		}
		if err := issue(ctx, q, inv, in, s.today()); err != nil {
			return err
		}
		if idempotencyKey != "" {
			resp, _ := json.Marshal(map[string]string{"invoiceId": id.String()})
			return q.SaveInvoiceIdempotencyKey(ctx, dbq.SaveInvoiceIdempotencyKeyParams{
				Key: idempotencyKey, Scope: scope, RequestHash: reqHash, Status: 200, Response: resp,
			})
		}
		return nil
	})
	if err != nil {
		return Invoice{}, err
	}
	return s.Get(ctx, id)
}

func issue(ctx context.Context, q *dbq.Queries, inv dbq.Invoice, in InvoiceIssueInput, today time.Time) error {
	var fe fieldErrors
	issueDate := today
	if in.IssueDate != "" {
		t, err := time.Parse(dateLayout, in.IssueDate)
		if err != nil {
			fe.add("body.issueDate", "must be a date like 2027-01-05")
		}
		issueDate = t
	}
	dueDate := issueDate
	if inv.IssueDate != nil && inv.DueDate != nil {
		dueDate = issueDate.Add(inv.DueDate.Sub(*inv.IssueDate))
	}

	lines, err := q.ListInvoiceLineItems(ctx, inv.ID)
	if err != nil {
		return err
	}
	if len(lines) == 0 {
		fe.add("body.lines", "add at least one line item before issuing")
	}
	profile, err := q.GetBusinessProfile(ctx, inv.BusinessProfileID)
	if err != nil {
		return err
	}
	client, err := q.GetClient(ctx, inv.ClientID)
	if err != nil {
		return err
	}
	var spec design.Spec
	if t, err := templates.Lookup(ctx, q, inv.TemplateID); err == nil {
		spec = t.Spec
	} else if errors.Is(err, templates.ErrNotFound) {
		fe.add("body.templateId", "the invoice's template no longer exists; pick another template")
	} else {
		return err
	}
	if err := fe.err(); err != nil {
		return err
	}

	// Gap-free numbering: the sequence row stays locked until this transaction ends,
	// so concurrent issues for the same profile take turns.
	year := issueDate.Year()
	period := business.Period(profile.InvoiceNumberFormat, year)
	seqKey := dbq.EnsureInvoiceNumberSequenceParams{BusinessProfileID: profile.ID, Period: period}
	if err := q.EnsureInvoiceNumberSequence(ctx, seqKey); err != nil {
		return err
	}
	seq, err := q.LockInvoiceNumberSequence(ctx, dbq.LockInvoiceNumberSequenceParams(seqKey))
	if err != nil {
		return err
	}
	if err := q.AdvanceInvoiceNumberSequence(ctx, dbq.AdvanceInvoiceNumberSequenceParams(seqKey)); err != nil {
		return err
	}
	number := business.FormatNumber(profile.InvoiceNumberFormat, profile.InvoicePrefix, year, seq)

	biz, err := business.Snapshot(ctx, q, profile)
	if err != nil {
		return err
	}
	bjson, err := json.Marshal(biz)
	if err != nil {
		return err
	}
	cjson, err := json.Marshal(clients.Snapshot(client))
	if err != nil {
		return err
	}
	djson, err := json.Marshal(spec)
	if err != nil {
		return err
	}
	if _, err := q.IssueInvoice(ctx, dbq.IssueInvoiceParams{
		ID: inv.ID, Number: &number, IssueDate: &issueDate, DueDate: &dueDate,
		BusinessSnapshot: bjson, ClientSnapshot: cjson, DesignSnapshot: djson,
	}); err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return conflict("the number %s is already used by another invoice from this business; change the number format or prefix in Settings", number)
		}
		return err
	}
	return audit(ctx, q, "invoice.issued", inv.ID, map[string]any{"number": number, "issueDate": issueDate.Format(dateLayout)})
}

// InvoiceVoidInput is the body of a void request.
type InvoiceVoidInput struct {
	Reason  string `json:"reason" minLength:"1" maxLength:"500" doc:"Why the invoice is void; kept on the record"`
	Replace bool   `json:"replace,omitempty" doc:"Also create a corrected draft copy that replaces this invoice"`
}

// Void marks an issued invoice void. Invoices with payments applied can't be
// voided until those payments are removed. With Replace, a new draft copy is
// created that records which invoice it replaces.
func (s *Service) Void(ctx context.Context, id uuid.UUID, in InvoiceVoidInput) (Invoice, *Invoice, error) {
	reason := strings.TrimSpace(in.Reason)
	if reason == "" {
		return Invoice{}, nil, &ValidationError{Message: "the void request has problems", Fields: []FieldError{{Location: "body.reason", Message: "say why the invoice is void"}}}
	}
	var replacementID *uuid.UUID
	err := s.tx(ctx, func(q *dbq.Queries) error {
		inv, err := q.GetInvoiceForUpdate(ctx, id)
		if err != nil {
			return notFound(err)
		}
		switch {
		case inv.Status == "draft":
			return conflict("drafts aren't voided; delete the draft instead")
		case inv.Status == "void":
			return conflict("this invoice is already void")
		case inv.AmountPaid.IsPositive():
			return conflict("this invoice has payments applied; remove them from the invoice first, then void it")
		}
		if _, err := q.VoidInvoice(ctx, dbq.VoidInvoiceParams{ID: id, VoidReason: reason}); err != nil {
			return err
		}
		data := map[string]any{"reason": reason}
		if in.Replace {
			r, err := duplicate(ctx, q, id, s.today(), &id)
			if err != nil {
				return err
			}
			replacementID = &r.ID
			data["replacementId"] = r.ID.String()
		}
		return audit(ctx, q, "invoice.voided", id, data)
	})
	if err != nil {
		return Invoice{}, nil, err
	}
	voided, err := s.Get(ctx, id)
	if err != nil || replacementID == nil {
		return voided, nil, err
	}
	r, err := s.Get(ctx, *replacementID)
	return voided, &r, err
}

func audit(ctx context.Context, q *dbq.Queries, action string, id uuid.UUID, data map[string]any) error {
	raw, err := json.Marshal(data)
	if err != nil {
		return err
	}
	return q.InsertInvoiceAudit(ctx, dbq.InsertInvoiceAuditParams{Action: action, EntityID: &id, Data: raw})
}
