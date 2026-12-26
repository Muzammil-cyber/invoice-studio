import { useListRecurringDraftsToReview, useListRecurringSchedules } from '@invoice-studio/api-client';
import { Link } from '@tanstack/react-router';
import { Repeat } from 'lucide-react';
import { unwrap } from '@/lib/api';
import { formatDate } from '@/lib/format';

/**
 * Dashboard card: recurring drafts waiting for review, and the next schedule
 * due. Shows nothing until the owner has a recurring schedule.
 */
export function RecurringDashboardCard() {
  const drafts = useListRecurringDraftsToReview();
  const schedules = useListRecurringSchedules();
  const d = drafts.data ? unwrap(drafts.data) : [];
  const s = schedules.data ? unwrap(schedules.data) : [];
  if (s.length === 0 && d.length === 0) return null;
  const next = s
    .filter((x) => x.status === 'active' && x.nextRunDate)
    .sort((a, b) => String(a.nextRunDate).localeCompare(String(b.nextRunDate)))[0];
  return (
    <section
      aria-labelledby="recurring-card"
      data-testid="recurring-dashboard-card"
      className="flex flex-wrap items-center justify-between gap-4 rounded-lg border border-line bg-panel px-4 py-3"
    >
      <div className="grid gap-0.5">
        <h2 id="recurring-card" className="flex items-center gap-1.5 text-[14px] font-semibold">
          <Repeat className="size-3.5" aria-hidden />
          {d.length > 0
            ? `${d.length} recurring ${d.length === 1 ? 'draft' : 'drafts'} ready to review`
            : 'Recurring invoices'}
        </h2>
        <p className="text-[12px] text-ink-muted">
          {next
            ? `Next: ${next.name} on ${formatDate(next.nextRunDate)}`
            : 'No active schedules. Drafts are only made, never issued or sent.'}
        </p>
      </div>
      <Link
        to={d.length > 0 ? '/invoices' : '/invoices/recurring'}
        className="text-[13px] font-medium text-accent hover:underline"
      >
        {d.length > 0 ? 'Review drafts' : 'Manage schedules'}
      </Link>
    </section>
  );
}
