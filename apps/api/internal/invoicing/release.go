package invoicing

import (
	"context"
	"slices"

	"github.com/google/uuid"

	"invoice-studio/api/internal/db/dbq"
)

// releaseRemoved marks time and expenses as unbilled when a saved draft no
// longer has the line or charge they produced. It must run before the draft's
// old lines are replaced.
func releaseRemoved(ctx context.Context, q *dbq.Queries, id uuid.UUID, d draft) error {
	lines, err := q.ListInvoiceLineItems(ctx, id)
	if err != nil {
		return err
	}
	charges, err := q.ListInvoiceCharges(ctx, id)
	if err != nil {
		return err
	}
	kept := slices.Clone(d.chargeSources)
	for _, l := range d.lines {
		kept = append(kept, l.source)
	}
	var removed []string
	gone := func(source string) {
		if source != "" && !slices.Contains(kept, source) {
			removed = append(removed, source)
		}
	}
	for _, l := range lines {
		gone(l.Source)
	}
	for _, c := range charges {
		gone(c.Source)
	}
	if len(removed) == 0 {
		return nil
	}
	expenses, err := q.InvoiceReleaseExpenses(ctx, dbq.InvoiceReleaseExpensesParams{InvoiceID: &id, Removed: removed})
	if err != nil {
		return err
	}
	logs, err := q.InvoiceReleaseWorkLogs(ctx, dbq.InvoiceReleaseWorkLogsParams{InvoiceID: &id, Removed: removed, Kept: kept})
	if err != nil || expenses+logs == 0 {
		return err
	}
	return audit(ctx, q, "invoice.billing_released", id, map[string]any{"expenses": expenses, "workLogs": logs})
}
