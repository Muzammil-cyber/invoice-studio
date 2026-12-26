import { useListRecurringDraftsToReview } from '@invoice-studio/api-client';
import { Link } from '@tanstack/react-router';
import { Repeat } from 'lucide-react';
import { unwrap } from '@/lib/api';
import { formatDate, formatMoney } from '@/lib/format';

/**
 * "Drafts ready to review" on the Invoices page: drafts recurring schedules
 * made that haven't been issued or deleted yet. Hidden when there are none.
 */
export function DraftsToReview() {
  const q = useListRecurringDraftsToReview();
  const drafts = q.data ? unwrap(q.data) : [];
  if (drafts.length === 0) return null;
  return (
    <section
      aria-labelledby="drafts-to-review"
      data-testid="drafts-to-review"
      className="grid gap-2 rounded-lg border border-accent/40 bg-accent-soft/40 px-4 py-3"
    >
      <div className="flex flex-wrap items-baseline justify-between gap-2">
        <h2 id="drafts-to-review" className="flex items-center gap-1.5 text-[14px] font-semibold">
          <Repeat className="size-3.5" aria-hidden /> Drafts ready to review ({drafts.length})
        </h2>
        <Link to="/invoices/recurring" className="text-[12px] text-accent hover:underline">
          Recurring schedules
        </Link>
      </div>
      <p className="text-[12px] text-ink-muted">
        Made by your recurring schedules. Check each one, then issue it; nothing was sent.
      </p>
      <ul className="grid gap-1 text-[13px]">
        {drafts.map((d) => (
          <li key={d.invoiceId} className="flex flex-wrap items-baseline justify-between gap-2">
            <Link
              to="/invoices/$invoiceId"
              params={{ invoiceId: d.invoiceId }}
              className="font-medium hover:text-accent hover:underline"
            >
              {d.clientName} · {d.scheduleName}
            </Link>
            <span className="text-ink-muted tabular-nums">
              {formatDate(d.periodStart)} – {formatDate(d.periodEnd)} · {formatMoney(d.total, d.currency)}
            </span>
          </li>
        ))}
      </ul>
    </section>
  );
}
