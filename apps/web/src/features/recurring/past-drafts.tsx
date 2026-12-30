import {
  type PreviewRecurringPastDraftsParams,
  type RecurringPastDrafts,
  usePreviewRecurringPastDrafts,
} from '@invoice-studio/api-client';
import { todayISO } from '@/features/work/lib';
import { unwrap } from '@/lib/api';
import { formatDate } from '@/lib/format';

/**
 * Shown when a schedule's start date is in the past: says how many drafts the
 * past periods would make, and makes them only if ticked.
 */
export function PastDrafts({
  rule,
  checked,
  onChange,
}: {
  rule: PreviewRecurringPastDraftsParams;
  checked: boolean;
  onChange: (checked: boolean) => void;
}) {
  const past = !!rule.startDate && rule.startDate < todayISO();
  const q = usePreviewRecurringPastDrafts(rule, { query: { enabled: past, retry: false } });
  const data = past && q.data ? (unwrap(q.data) as RecurringPastDrafts) : undefined;
  if (!data?.count) return null;
  const { count, firstDate } = data;
  const months = rule.frequency === 'monthly' && (rule.interval ?? 1) === 1;
  const noun = months ? (count === 1 ? 'month' : 'months') : count === 1 ? 'period' : 'periods';
  const then = firstDate ? ` The next one after that is on ${formatDate(firstDate)}.` : '';
  return (
    <div className="grid gap-1 rounded-md border-l-2 border-accent bg-accent-soft/50 px-3 py-2 text-[13px]">
      <label className="flex items-center gap-2 font-medium">
        <input type="checkbox" checked={checked} onChange={(e) => onChange(e.target.checked)} />
        Also create drafts for past {months ? 'months' : 'periods'}
      </label>
      <p role="status" className="text-ink-muted">
        {checked
          ? `${count} ${count === 1 ? 'draft' : 'drafts'} will be made for past ${noun}, within the hour.${then}`
          : `${count} past ${noun} will be skipped.${firstDate ? ` The first draft is on ${formatDate(firstDate)}.` : ''}`}
      </p>
    </div>
  );
}
