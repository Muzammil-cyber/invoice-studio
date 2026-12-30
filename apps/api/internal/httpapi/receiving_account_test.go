package httpapi

import (
	"net/http"
	"testing"

	"invoice-studio/api/internal/business"
	"invoice-studio/api/internal/finance"
	"invoice-studio/api/internal/payments"
)

func TestReceivingAccountDetailsAndMovingAPayment(t *testing.T) {
	f := newRecurringFixture(t)
	account := func(name, currency string, details []map[string]string) finance.FinanceAccount {
		return workPost[finance.FinanceAccount](t, f.ts, "/api/v1/accounts", map[string]any{
			"name": name, "kind": "bank", "currency": currency, "openingDate": "2027-01-01", "paymentDetails": details,
		}, http.StatusCreated)
	}
	main := account("Main", "USD", []map[string]string{{"label": "IBAN", "value": "XX00 1111"}})
	other := account("Other", "USD", nil)
	euro := account("Euro", "EUR", nil)

	// The profile picks the account; invoices print its details.
	profile := workGet[business.BusinessProfile](t, f.ts, "/api/v1/business-profiles/"+f.profile)
	update := map[string]any{
		"name": profile.Name, "defaultCurrency": profile.DefaultCurrency, "defaultPaymentTerms": profile.DefaultPaymentTerms,
		"defaultTemplateId": profile.DefaultTemplateID, "invoicePrefix": profile.InvoicePrefix,
		"invoiceNumberFormat": profile.InvoiceNumberFormat, "paymentDetails": []any{}, "receivingAccountId": main.ID,
	}
	f.expect(t, f.ts.do(http.MethodPut, "/api/v1/business-profiles/"+f.profile, update), http.StatusOK)

	pay := workPost[payments.PaymentDetail](t, f.ts, "/api/v1/payments", map[string]any{
		"clientId": f.client, "currency": "USD", "amount": "100.00", "receivedOn": "2027-02-01",
	}, http.StatusCreated)
	st := workPost[finance.FinanceSettlement](t, f.ts, "/api/v1/payments/"+pay.ID.String()+"/settlements", map[string]any{
		"accountId": main.ID, "amountCredited": "98.00", "fee": "2.00", "settledOn": "2027-02-01",
	}, http.StatusCreated)

	f.expect(t, f.ts.do(http.MethodPost, "/api/v1/settlements/"+st.ID.String()+"/move", map[string]any{"accountId": euro.ID}), http.StatusUnprocessableEntity)
	moved := workPost[finance.FinanceSettlement](t, f.ts, "/api/v1/settlements/"+st.ID.String()+"/move", map[string]any{"accountId": other.ID}, http.StatusOK)
	if moved.AccountID != other.ID || moved.ID == st.ID {
		t.Fatalf("moved: %+v", moved)
	}
	balance := func(a finance.FinanceAccount) string {
		return workGet[finance.FinanceAccount](t, f.ts, "/api/v1/accounts/"+a.ID.String()).Balance
	}
	if balance(main) != "0.00" || balance(other) != "98.00" {
		t.Fatalf("balances: %s, %s", balance(main), balance(other))
	}

	// Leaving paymentDetails out of an update keeps what was saved.
	kept := decode[finance.FinanceAccount](t, f.ts.do(http.MethodPut, "/api/v1/accounts/"+main.ID.String(), map[string]any{
		"name": "Main", "kind": "bank", "currency": "USD", "openingDate": "2027-01-01",
	}))
	if len(kept.PaymentDetails) != 1 {
		t.Fatalf("details lost: %+v", kept)
	}
}
