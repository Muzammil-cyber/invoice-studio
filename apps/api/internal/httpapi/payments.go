package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"invoice-studio/api/internal/payments"
)

type PaymentOutput struct {
	Body payments.PaymentDetail
}

type RecordPaymentInput struct {
	IdempotencyKey string `header:"Idempotency-Key" maxLength:"200" doc:"Retrying with the same key and body returns the first response instead of recording the payment twice"`
	Body           payments.PaymentInput
}

type RecordPaymentOutput struct {
	Replayed string `header:"Idempotent-Replayed" doc:"\"true\" when this is the stored response of an earlier request with the same key"`
	Body     payments.PaymentDetail
}

type PaymentListInput struct {
	ClientID      string `query:"clientId" doc:"Only this client's payments"`
	Currency      string `query:"currency" doc:"Only payments in this currency"`
	From          string `query:"from" doc:"Received on or after (YYYY-MM-DD)"`
	To            string `query:"to" doc:"Received on or before (YYYY-MM-DD)"`
	IncludeVoided bool   `query:"includeVoided" doc:"Include voided payments"`
	Cursor        string `query:"cursor" doc:"nextCursor from the previous page"`
	Limit         int    `query:"limit" minimum:"1" maximum:"200" default:"50"`
}

type PaymentListOutput struct {
	Body payments.PaymentPage
}

type PaymentIDInput struct {
	ID string `path:"id"`
}

type UpdatePaymentInput struct {
	ID   string `path:"id"`
	Body payments.PaymentUpdate
}

type VoidPaymentInput struct {
	ID   string `path:"id"`
	Body struct {
		Reason string `json:"reason" maxLength:"500" doc:"Why the payment is voided, e.g. \"Payment bounced\""`
	}
}

type AllocatePaymentInput struct {
	ID   string `path:"id"`
	Body struct {
		InvoiceID uuid.UUID `json:"invoiceId"`
		Amount    string    `json:"amount,omitempty" doc:"Decimal string. Leave out to apply as much as possible."`
	}
}

type RemoveAllocationInput struct {
	ID           string `path:"id"`
	AllocationID string `path:"allocationId"`
}

type ApplyCreditInput struct {
	ID   string `path:"id" doc:"Client ID"`
	Body struct {
		InvoiceID uuid.UUID `json:"invoiceId"`
		Amount    string    `json:"amount,omitempty" doc:"Decimal string. Leave out to apply as much credit as the invoice can take."`
	}
}

type ApplyCreditOutput struct {
	Body payments.ApplyCreditResult
}

type ClientCreditOutput struct {
	Body payments.ClientCredit
}

type InvoicePaymentsOutput struct {
	Body payments.InvoicePayments
}

type OpenInvoicesInput struct {
	ClientID string `query:"clientId" doc:"Only this client's invoices"`
	Currency string `query:"currency" doc:"Only invoices in this currency"`
}

type OpenInvoicesOutput struct {
	Body []payments.OpenInvoice
}

// registerPayments registers: Payments, allocations to invoices, client credit.
func registerPayments(api huma.API, d Deps) {
	svc := payments.New(d.DB)
	tags := []string{"Payments"}

	huma.Register(api, huma.Operation{
		OperationID:   "recordPayment",
		Method:        http.MethodPost,
		Path:          "/api/v1/payments",
		Summary:       "Record a payment",
		Description:   "Records money received from a client and applies it to issued invoices. Whatever is not allocated becomes the client's credit in that currency. Send dryRun to check a payment and see the resulting allocations and credit without saving.",
		Tags:          tags,
		DefaultStatus: http.StatusCreated,
	}, func(ctx context.Context, in *RecordPaymentInput) (*RecordPaymentOutput, error) {
		var idem *payments.Idempotency
		if key := strings.TrimSpace(in.IdempotencyKey); key != "" {
			raw, err := json.Marshal(in.Body)
			if err != nil {
				return nil, err
			}
			sum := sha256.Sum256(raw)
			idem = &payments.Idempotency{Key: key, Scope: "POST /api/v1/payments", RequestHash: hex.EncodeToString(sum[:])}
		}
		res, err := svc.Record(ctx, in.Body, idem)
		if err != nil {
			return nil, paymentError(err)
		}
		out := &RecordPaymentOutput{Body: res.Payment}
		if res.Replayed {
			out.Replayed = "true"
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "listPayments",
		Method:      http.MethodGet,
		Path:        "/api/v1/payments",
		Summary:     "List payments",
		Description: "Newest first. Voided payments are left out unless includeVoided is set.",
		Tags:        tags,
	}, func(ctx context.Context, in *PaymentListInput) (*PaymentListOutput, error) {
		f := payments.ListFilter{Currency: in.Currency, From: in.From, To: in.To, IncludeVoided: in.IncludeVoided, Cursor: in.Cursor, Limit: in.Limit}
		if in.ClientID != "" {
			id, err := uuid.Parse(in.ClientID)
			if err != nil {
				return nil, huma.Error422UnprocessableEntity("clientId is not a valid ID", &huma.ErrorDetail{Location: "query.clientId", Message: "not a valid ID"})
			}
			f.ClientID = &id
		}
		page, err := svc.List(ctx, f)
		if err != nil {
			return nil, paymentError(err)
		}
		return &PaymentListOutput{Body: page}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "listOpenInvoices",
		Method:      http.MethodGet,
		Path:        "/api/v1/payments/open-invoices",
		Summary:     "Issued invoices with a balance",
		Description: "Invoices a payment can be applied to, soonest due first.",
		Tags:        tags,
	}, func(ctx context.Context, in *OpenInvoicesInput) (*OpenInvoicesOutput, error) {
		var clientID *uuid.UUID
		if in.ClientID != "" {
			id, err := uuid.Parse(in.ClientID)
			if err != nil {
				return nil, huma.Error422UnprocessableEntity("clientId is not a valid ID", &huma.ErrorDetail{Location: "query.clientId", Message: "not a valid ID"})
			}
			clientID = &id
		}
		list, err := svc.OpenInvoices(ctx, clientID, in.Currency)
		if err != nil {
			return nil, paymentError(err)
		}
		return &OpenInvoicesOutput{Body: list}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "getPayment",
		Method:      http.MethodGet,
		Path:        "/api/v1/payments/{id}",
		Summary:     "Get a payment with its allocations",
		Tags:        tags,
	}, func(ctx context.Context, in *PaymentIDInput) (*PaymentOutput, error) {
		id, err := parsePathID(in.ID, "Payment not found.")
		if err != nil {
			return nil, err
		}
		p, err := svc.Get(ctx, id)
		if err != nil {
			return nil, paymentError(err)
		}
		return &PaymentOutput{Body: p}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "updatePayment",
		Method:      http.MethodPut,
		Path:        "/api/v1/payments/{id}",
		Summary:     "Edit a payment",
		Description: "Edits the date, method, reference and notes. The amount and currency can change only while nothing is allocated.",
		Tags:        tags,
	}, func(ctx context.Context, in *UpdatePaymentInput) (*PaymentOutput, error) {
		id, err := parsePathID(in.ID, "Payment not found.")
		if err != nil {
			return nil, err
		}
		p, err := svc.Update(ctx, id, in.Body)
		if err != nil {
			return nil, paymentError(err)
		}
		return &PaymentOutput{Body: p}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "voidPayment",
		Method:      http.MethodPost,
		Path:        "/api/v1/payments/{id}/void",
		Summary:     "Void a payment",
		Description: "Releases the payment's allocations, so the invoices it paid owe that money again. The payment stays on record with the reason.",
		Tags:        tags,
	}, func(ctx context.Context, in *VoidPaymentInput) (*PaymentOutput, error) {
		id, err := parsePathID(in.ID, "Payment not found.")
		if err != nil {
			return nil, err
		}
		p, err := svc.Void(ctx, id, in.Body.Reason)
		if err != nil {
			return nil, paymentError(err)
		}
		return &PaymentOutput{Body: p}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "allocatePayment",
		Method:        http.MethodPost,
		Path:          "/api/v1/payments/{id}/allocations",
		Summary:       "Apply a payment's credit to an invoice",
		Tags:          tags,
		DefaultStatus: http.StatusCreated,
	}, func(ctx context.Context, in *AllocatePaymentInput) (*PaymentOutput, error) {
		id, err := parsePathID(in.ID, "Payment not found.")
		if err != nil {
			return nil, err
		}
		p, err := svc.Allocate(ctx, id, in.Body.InvoiceID, optional(in.Body.Amount))
		if err != nil {
			return nil, paymentError(err)
		}
		return &PaymentOutput{Body: p}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "removePaymentAllocation",
		Method:      http.MethodDelete,
		Path:        "/api/v1/payments/{id}/allocations/{allocationId}",
		Summary:     "Remove an allocation",
		Description: "The amount returns to the payment as client credit.",
		Tags:        tags,
	}, func(ctx context.Context, in *RemoveAllocationInput) (*PaymentOutput, error) {
		id, err := parsePathID(in.ID, "Payment not found.")
		if err != nil {
			return nil, err
		}
		allocID, err := parsePathID(in.AllocationID, "Allocation not found.")
		if err != nil {
			return nil, err
		}
		p, err := svc.RemoveAllocation(ctx, id, allocID)
		if err != nil {
			return nil, paymentError(err)
		}
		return &PaymentOutput{Body: p}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "applyClientCredit",
		Method:      http.MethodPost,
		Path:        "/api/v1/clients/{id}/apply-credit",
		Summary:     "Apply client credit to an invoice",
		Description: "Applies the client's credit in the invoice's currency, drawing from the oldest payments first.",
		Tags:        tags,
	}, func(ctx context.Context, in *ApplyCreditInput) (*ApplyCreditOutput, error) {
		id, err := parsePathID(in.ID, "Client not found.")
		if err != nil {
			return nil, err
		}
		res, err := svc.ApplyCredit(ctx, id, in.Body.InvoiceID, optional(in.Body.Amount))
		if err != nil {
			return nil, paymentError(err)
		}
		return &ApplyCreditOutput{Body: res}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "getClientCredit",
		Method:      http.MethodGet,
		Path:        "/api/v1/clients/{id}/credit",
		Summary:     "A client's credit per currency",
		Tags:        tags,
	}, func(ctx context.Context, in *PaymentIDInput) (*ClientCreditOutput, error) {
		id, err := parsePathID(in.ID, "Client not found.")
		if err != nil {
			return nil, err
		}
		res, err := svc.CreditForClient(ctx, id)
		if err != nil {
			return nil, paymentError(err)
		}
		return &ClientCreditOutput{Body: res}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "listInvoicePayments",
		Method:      http.MethodGet,
		Path:        "/api/v1/invoices/{id}/payments",
		Summary:     "Payments applied to an invoice",
		Description: "Also returns the client's available credit in the invoice's currency.",
		Tags:        tags,
	}, func(ctx context.Context, in *PaymentIDInput) (*InvoicePaymentsOutput, error) {
		id, err := parsePathID(in.ID, "Invoice not found.")
		if err != nil {
			return nil, err
		}
		res, err := svc.ForInvoice(ctx, id)
		if err != nil {
			return nil, paymentError(err)
		}
		return &InvoicePaymentsOutput{Body: res}, nil
	})
}

func parsePathID(s, notFoundMsg string) (uuid.UUID, error) {
	id, err := uuid.Parse(s)
	if err != nil {
		return uuid.Nil, huma.Error404NotFound(notFoundMsg)
	}
	return id, nil
}

func optional(s string) *string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return &s
}

// paymentError turns a payments.Error into an HTTP problem.
func paymentError(err error) error {
	var pe *payments.Error
	if !errors.As(err, &pe) {
		return err
	}
	switch pe.Kind {
	case payments.NotFound:
		return huma.Error404NotFound(pe.Message)
	case payments.Conflict:
		return huma.Error409Conflict(pe.Message)
	default:
		if pe.Field != "" {
			return huma.Error422UnprocessableEntity(pe.Message, &huma.ErrorDetail{Location: pe.Field, Message: pe.Message})
		}
		return huma.Error422UnprocessableEntity(pe.Message)
	}
}
