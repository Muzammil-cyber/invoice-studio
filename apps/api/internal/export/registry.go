// Package export writes a full, self-describing copy of everything the owner
// has stored (Settings → Export): one ZIP with every table as JSON and CSV,
// every stored file, a README.md and a manifest.json describing each file and
// field. It is the "no lock-in" guarantee: nothing in Invoice Studio is kept
// in a form you can't take with you.
//
// Rules:
//   - Secrets never leave: password hashes, session tokens, idempotency keys,
//     internal storage paths and raw AI request/response bodies are excluded.
//   - Rows are streamed from one read-only snapshot straight into the ZIP;
//     nothing is held in memory.
//   - Every table in the database is either in Registry or in Excluded (a test
//     enforces it), so a table added by a new migration can't be forgotten.
package export

import "strings"

// Entity is one exported table.
type Entity struct {
	// Table is the database table. Its file names are json/<Table>.json and
	// csv/<Table>.csv; field names are the column names, which are stable.
	Table       string
	Description string
	// Omit lists columns that are never exported (secrets, internal paths,
	// raw AI payloads).
	Omit []string
	// Fields describes notable columns; every column is listed in the
	// manifest with its type either way.
	Fields map[string]string
}

// Registry is every exported table, in a readable order (parents before
// children). To export a new table, add it here: one line is enough, columns
// are discovered from the database.
var Registry = []Entity{
	{Table: "owner", Description: "The owner account (name and email). The password hash is never exported.", Omit: []string{"password_hash"}},
	{Table: "app_settings", Description: "Application settings, such as the reporting currency."},
	{Table: "business_profiles", Description: "Business profiles: the identity, payment details, numbering and defaults printed on invoices.",
		Fields: map[string]string{
			"invoice_number_format":  "Tokens: {prefix}, {year}, {seq} or {seq:N}",
			"estimate_number_format": "Same tokens as invoice_number_format",
			"payment_details":        "JSON list of {label, value}",
			"locale":                 "Language of month names in recurring placeholders",
		}},
	{Table: "clients", Description: "Clients (shared by all business profiles)."},
	{Table: "files", Description: "Stored files (logos, invoice PDFs, receipts, contract files). The bytes are in files/<id>/<filename> in this archive.", Omit: []string{"storage_key"}},
	{Table: "templates", Description: "Saved invoice designs."},
	{Table: "template_versions", Description: "Every saved version of each design.", Fields: map[string]string{"spec": "The design as JSON (Invoice Studio's design file format)"}},
	{Table: "invoice_number_sequences", Description: "Next invoice number per business profile and period (gap-free numbering)."},
	{Table: "invoices", Description: "Invoices. Issued invoices carry frozen copies of the business, client and design they were issued with.",
		Fields: map[string]string{
			"business_snapshot": "Business profile frozen at issue (JSON)",
			"client_snapshot":   "Client frozen at issue (JSON)",
			"design_snapshot":   "Design frozen at issue (JSON)",
			"status":            "draft, issued or void",
		}},
	{Table: "invoice_line_items", Description: "Invoice lines.", Fields: map[string]string{"source": "Where the line came from (work_log:…, work_group:…, expense:…); empty when typed"}},
	{Table: "invoice_taxes", Description: "Taxes on invoices."},
	{Table: "invoice_charges", Description: "Extra charges on invoices."},
	{Table: "generated_documents", Description: "PDFs produced for issued invoices (bytes under files/)."},
	{Table: "payments", Description: "Money received from clients."},
	{Table: "payment_allocations", Description: "How much of each payment went to which invoice."},
	{Table: "exchange_rates", Description: "Exchange-rate snapshots: 1 base = rate quote."},
	{Table: "financial_accounts", Description: "Bank accounts, wallets, cash and cards.",
		Fields: map[string]string{"payment_details": "JSON list of {label, value}"}},
	{Table: "transfers", Description: "Money moved between your own accounts."},
	{Table: "currency_conversions", Description: "Currency exchanges between accounts."},
	{Table: "bank_import_mappings", Description: "Saved column mappings for each account's statement CSVs."},
	{Table: "bank_imports", Description: "Bank-statement CSV imports: file name, mapping used and row counts."},
	{Table: "transactions", Description: "Money in or out of an account (signed amounts in the account's currency).",
		Fields: map[string]string{
			"source":                 "entered or import",
			"raw_row":                "The original statement row, for imported transactions (JSON)",
			"matched_transaction_id": "For an imported row matched during reconciliation: the record it duplicates",
		}},
	{Table: "payment_settlements", Description: "Where payments landed, at what rate."},
	{Table: "fx_differences", Description: "Realised exchange gains (positive) and losses (negative)."},
	{Table: "ai_feature_settings", Description: "Which AI features are switched on."},
	{Table: "ai_generations", Description: "AI request log metadata: feature, provider, model, outcome, token use and timing. What was sent and received is not exported.", Omit: []string{"request", "response"}},
	{Table: "projects", Description: "Projects."},
	{Table: "contracts", Description: "Contracts."},
	{Table: "contract_files", Description: "Files attached to contracts (bytes under files/)."},
	{Table: "estimate_number_sequences", Description: "Next estimate number per business profile and period."},
	{Table: "estimates", Description: "Estimates (quotes)."},
	{Table: "estimate_line_items", Description: "Estimate lines."},
	{Table: "estimate_taxes", Description: "Taxes on estimates."},
	{Table: "estimate_charges", Description: "Extra charges on estimates."},
	{Table: "work_logs", Description: "Time and work entries."},
	{Table: "expenses", Description: "Expenses."},
	{Table: "expense_files", Description: "Receipts attached to expenses (bytes under files/)."},
	{Table: "recurring_schedules", Description: "Recurring invoice schedules (they only ever create drafts)."},
	{Table: "recurring_schedule_lines", Description: "Lines copied onto each recurring draft (placeholders such as {month} unrendered)."},
	{Table: "recurring_schedule_taxes", Description: "Taxes copied onto each recurring draft."},
	{Table: "recurring_schedule_charges", Description: "Charges copied onto each recurring draft."},
	{Table: "recurring_runs", Description: "Periods each schedule has created a draft for."},
	{Table: "audit_log", Description: "Every state change: what happened, to which record, when."},
}

// Excluded lists tables that are deliberately not exported, and why.
var Excluded = map[string]string{
	"sessions":         "sign-in session tokens (secret)",
	"idempotency_keys": "saved responses for request retries (internal, short-lived)",
	"backups":          "backup run history (operational, describes server files)",
	"data_exports":     "export run history (operational)",
	"goose_db_version": "database migration bookkeeping",
}

// excludedPrefixes are tables owned by libraries (the River job queue).
var excludedPrefixes = []string{"river_"}

// IsExcluded reports whether a table is deliberately left out, and why.
func IsExcluded(table string) (string, bool) {
	if why, ok := Excluded[table]; ok {
		return why, true
	}
	for _, p := range excludedPrefixes {
		if strings.HasPrefix(table, p) {
			return "background job queue (internal)", true
		}
	}
	return "", false
}
