// Package assistant implements Invoice Studio's AI features on top of
// internal/ai: design generation and changes, design critique, invoice
// writing, "prepare my usual invoice", invoice review, follow-up drafts,
// finance Q&A and document understanding.
//
// Rules every feature follows (and states in its prompt):
//
//   - AI is optional. Each feature has its own switch, everything is off while
//     no provider is configured, and core invoicing never depends on it.
//   - Results are structured proposals the owner reviews. Nothing here saves,
//     issues, records payments or sends messages; the owner applies a proposal
//     through the normal, non-AI endpoints.
//   - The model never invents or changes financial details. Amounts, rates,
//     quantities and currencies are copied from stored data by Go and any
//     change the model makes to them is rejected.
//   - What may be sent is controlled per feature (context controls), and
//     every request is written to ai_generations.
package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	aifiles "invoice-studio/api/ai"
	"invoice-studio/api/internal/ai"
	"invoice-studio/api/internal/db/dbq"
	"invoice-studio/api/internal/financetools"
	"invoice-studio/api/internal/invoicing"
)

// Feature keys, as stored in ai_feature_settings.
const (
	FeatureDesign         = "design"
	FeatureInvoiceWriting = "invoice_writing"
	FeatureInvoiceReview  = "invoice_review"
	FeatureFollowUps      = "follow_ups"
	FeatureFinanceQA      = "finance_qa"
	FeatureDocuments      = "documents"
	// FeatureExpenseCategories suggests categories for expenses.
	FeatureExpenseCategories = "expense_categorization"
)

// Context control keys.
const (
	ContextClientNames   = "clientNames"
	ContextBusinessName  = "businessName"
	ContextCurrentDesign = "currentDesign"
	ContextAmounts       = "amounts"
)

// ContextOption is one "may this be sent?" switch of a feature.
type ContextOption struct {
	Key         string
	Label       string
	Description string
	Default     bool
}

// FeatureInfo describes a feature: its label, the skills it loads and the
// context it may send.
type FeatureInfo struct {
	Key         string
	Label       string
	Description string
	Skills      []string
	Context     []ContextOption
}

var designSkills = []string{"designspec-authoring", "invoice-design-principles", "typography-pairing", "color-and-contrast", "design-styles-catalog"}
var critiqueSkills = []string{"designspec-authoring", "invoice-design-principles", "color-and-contrast", "design-critique"}
var financeSkills = []string{"finance-reporting-rules", "finance-tools-usage", "report-narration"}

var clientNamesOption = ContextOption{ContextClientNames, "Send client names", "Off: clients are sent as \"Client 1\", \"Client 2\" and the names are put back only on your screen.", false}

// Features lists every AI feature in display order.
var Features = []FeatureInfo{
	{
		Key: FeatureDesign, Label: "Design generation",
		Description: "Describe a look and get invoice designs to preview, or ask for changes to the design you're editing. Also critiques a design. Nothing is saved until you save it in Design Studio.",
		Skills:      append(append([]string{}, designSkills...), "design-critique"),
		Context:     []ContextOption{{ContextCurrentDesign, "Send the design you're editing", "Needed to change or critique the current design. Designs contain no client or money data.", true}},
	},
	{
		Key: FeatureInvoiceWriting, Label: "Invoice writing",
		Description: "Turns rough notes into line descriptions for a draft, and prepares your usual invoice for a client from their recent invoices. Quantities, rates and amounts are never changed by AI.",
		Context:     []ContextOption{clientNamesOption},
	},
	{
		Key: FeatureInvoiceReview, Label: "Invoice review",
		Description: "Checks a draft for missing or unclear information before you issue it, and suggests clearer wording. It never edits the invoice.",
		Context:     []ContextOption{clientNamesOption},
	},
	{
		Key: FeatureFollowUps, Label: "Follow-up drafts",
		Description: "Drafts a reminder, thank-you or confirmation message for an invoice for you to copy. Nothing is ever sent.",
		Context: []ContextOption{
			clientNamesOption,
			{ContextBusinessName, "Send your business name", "Used to sign the message.", true},
		},
	},
	{
		Key: FeatureFinanceQA, Label: "Finance questions",
		Description: "Answers questions about your invoices, payments, accounts, transfers, FX gains and losses, fees, expenses, projects and time using fixed, read-only lookups. Answers state the dates, currency and assumptions used; amounts in different currencies are never added together.",
		Skills:      financeSkills,
		Context:     []ContextOption{clientNamesOption},
	},
	{
		Key: FeatureDocuments, Label: "Document understanding",
		Description: "Reads pasted text or a text PDF (such as a contract) and proposes terms with the passage each came from, for you to check and apply to the contract or a project. Scanned documents aren't supported.",
	},
	{
		Key: FeatureExpenseCategories, Label: "Expense categorization",
		Description: "Suggests a category for uncategorized expenses from their vendor and description, using your existing categories (new ones are clearly marked). Nothing changes until you apply a suggestion, and amounts, dates and currencies are never touched.",
		Context: []ContextOption{
			{ContextAmounts, "Send amounts and dates", "Helps tell a subscription from a one-off purchase. Off: only the vendor and description are sent.", true},
		},
	},
}

// Feature returns a feature's info.
func Feature(key string) (FeatureInfo, bool) {
	for _, f := range Features {
		if f.Key == key {
			return f, true
		}
	}
	return FeatureInfo{}, false
}

// Service runs AI features.
type Service struct {
	provider ai.Provider // nil when AI is off
	pool     *pgxpool.Pool
	q        *dbq.Queries
	skills   ai.Skills
	invoices *invoicing.Service
	log      *slog.Logger
	// FinanceTools are the read-only tools finance Q&A may call. Other
	// features register more (accounts, transactions, expenses) at start-up.
	FinanceTools *ai.Registry
	// Now returns the current time; tests may replace it.
	Now func() time.Time
}

// New returns a Service. provider may be nil (AI off).
func New(provider ai.Provider, pool *pgxpool.Pool, invoices *invoicing.Service, log *slog.Logger) (*Service, error) {
	skills, err := ai.LoadSkills(aifiles.Skills, "skills")
	if err != nil {
		return nil, fmt.Errorf("ai skills: %w", err)
	}
	for _, f := range Features {
		if _, err := skills.Pick(f.Skills...); err != nil {
			return nil, fmt.Errorf("feature %s: %w", f.Key, err)
		}
	}
	tools := ai.NewRegistry()
	if err := financetools.Register(tools); err != nil {
		return nil, err
	}
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	s := &Service{provider: provider, pool: pool, skills: skills, invoices: invoices, log: log, FinanceTools: tools, Now: time.Now}
	if pool != nil {
		s.q = dbq.New(pool)
	}
	return s, nil
}

// NewProvider builds the provider from configuration. For the test-only mock
// provider it plugs in FixtureHandler, which answers every feature with
// fixed, rule-abiding output.
func NewProvider(c ai.Config) (ai.Provider, error) {
	if c.Provider == ai.ProviderMock && c.MockHandler == nil {
		c.MockHandler = FixtureHandler
	}
	return ai.New(c)
}

// Provider returns the configured provider, or nil.
func (s *Service) Provider() ai.Provider { return s.provider }

// Skills returns the loaded skill set.
func (s *Service) Skills() ai.Skills { return s.skills }

// today is the current date at UTC midnight, matching DATE columns.
func (s *Service) today() time.Time {
	y, m, d := s.Now().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// Settings is a feature's switch and context controls.
type Settings struct {
	Enabled bool
	Context map[string]bool
}

// Allows reports whether a context control is on.
func (st Settings) Allows(key string) bool { return st.Context[key] }

// Settings returns a feature's stored settings with defaults filled in.
func (s *Service) Settings(ctx context.Context, feature string) (Settings, error) {
	info, ok := Feature(feature)
	if !ok {
		return Settings{}, &Error{Kind: NotFound, Message: "There is no AI feature called " + feature + "."}
	}
	st := Settings{Context: map[string]bool{}}
	for _, o := range info.Context {
		st.Context[o.Key] = o.Default
	}
	if s.q == nil {
		return st, nil
	}
	row, err := s.q.AIGetFeatureSetting(ctx, feature)
	if errors.Is(err, pgx.ErrNoRows) {
		return st, nil
	}
	if err != nil {
		return st, err
	}
	st.Enabled = row.Enabled
	var stored map[string]bool
	_ = json.Unmarshal(row.Context, &stored)
	for _, o := range info.Context {
		if v, ok := stored[o.Key]; ok {
			st.Context[o.Key] = v
		}
	}
	return st, nil
}

// UpdateSettings stores a feature's switch and context controls. Unknown
// context keys are rejected; missing ones keep their current value.
func (s *Service) UpdateSettings(ctx context.Context, feature string, enabled bool, context map[string]bool) (Settings, error) {
	info, ok := Feature(feature)
	if !ok {
		return Settings{}, &Error{Kind: NotFound, Message: "There is no AI feature called " + feature + "."}
	}
	if enabled && s.provider == nil {
		return Settings{}, &Error{Kind: NotConfigured, Message: notConfiguredMessage}
	}
	cur, err := s.Settings(ctx, feature)
	if err != nil {
		return Settings{}, err
	}
	for k, v := range context {
		known := false
		for _, o := range info.Context {
			known = known || o.Key == k
		}
		if !known {
			return Settings{}, &Error{Kind: Invalid, Field: "body.context." + k, Message: fmt.Sprintf("%s has no context control %q", info.Label, k)}
		}
		cur.Context[k] = v
	}
	raw, err := json.Marshal(cur.Context)
	if err != nil {
		return Settings{}, err
	}
	if _, err := s.q.AIUpsertFeatureSetting(ctx, dbq.AIUpsertFeatureSettingParams{Feature: feature, Enabled: enabled, Context: raw}); err != nil {
		return Settings{}, err
	}
	cur.Enabled = enabled
	return cur, nil
}

const notConfiguredMessage = "AI isn't set up on this server. Set AI_PROVIDER (and AI_MODEL, AI_API_KEY or AI_BASE_URL) in the server's environment, then restart it."

// Check reports whether a feature may run: AI is configured and the
// feature's switch is on.
func (s *Service) Check(ctx context.Context, feature string) error {
	_, err := s.begin(ctx, feature)
	return err
}

// begin checks that a feature may run and returns its settings.
func (s *Service) begin(ctx context.Context, feature string) (Settings, error) {
	if s.provider == nil {
		return Settings{}, &Error{Kind: NotConfigured, Message: notConfiguredMessage}
	}
	st, err := s.Settings(ctx, feature)
	if err != nil {
		return st, err
	}
	if !st.Enabled {
		info, _ := Feature(feature)
		return st, &Error{Kind: Disabled, Message: info.Label + " is turned off. Turn it on in Settings → AI."}
	}
	return st, nil
}

// ErrorKind classifies feature errors for the HTTP layer.
type ErrorKind int

const (
	// NotConfigured: no AI provider (409).
	NotConfigured ErrorKind = iota + 1
	// Disabled: the feature's switch is off (403).
	Disabled
	// NotFound: an id in the request doesn't exist (404).
	NotFound
	// Conflict: the record's state doesn't allow this (409).
	Conflict
	// Invalid: the request is wrong (422).
	Invalid
	// Rejected: the model's output broke a rule and was thrown away (422).
	Rejected
	// Provider: the AI provider failed (502, or 504 on timeout).
	Provider
)

// Error is a user-facing feature error.
type Error struct {
	Kind    ErrorKind
	Field   string
	Message string
	// Timeout is set for Provider errors that were timeouts.
	Timeout bool
	// Details lists individual problems (e.g. design validation issues).
	Details []Detail
}

// Detail is one problem in an Error.
type Detail struct {
	Location string
	Message  string
}

func (e *Error) Error() string { return e.Message }

func providerError(err error) *Error {
	ae := ai.AsError(err)
	return &Error{Kind: Provider, Message: ae.Message, Timeout: ae.Kind == ai.ErrTimeout}
}
