import {
  endRecurringSchedule,
  pauseRecurringSchedule,
  type RecurringSchedule,
  resumeRecurringSchedule,
  useListRecurringSchedules,
} from '@invoice-studio/api-client';
import { useQueryClient } from '@tanstack/react-query';
import { Link } from '@tanstack/react-router';
import { ChevronLeft, LoaderCircle, Plus } from 'lucide-react';
import { useState } from 'react';
import { Button, buttonVariants } from '@/components/ui/controls';
import { FormError } from '@/components/ui/form';
import { Badge, EmptyState, PageBody, PageHeader } from '@/components/ui/page';
import { errorMessage, unwrap } from '@/lib/api';
import { formatDate, formatMoney } from '@/lib/format';
import { invalidateRecurring } from './cache';
import { DraftsToReview } from './drafts-to-review';
import { nextRunText, runsText, statusLabel, statusTone } from './model';
import { ScheduleDialog } from './schedule-dialogs';

/** Invoices → Recurring: every schedule, with pause, resume, end and edit. */
export function SchedulesPage() {
  const list = useListRecurringSchedules();
  const items = list.data ? unwrap(list.data) : undefined;
  const [editing, setEditing] = useState<RecurringSchedule | 'new' | null>(null);
  return (
    <>
      <PageHeader
        title={
          <span className="flex items-center gap-2">
            <Link to="/invoices" aria-label="Invoices" className="text-ink-muted hover:text-ink">
              <ChevronLeft className="size-5" />
            </Link>
            Recurring invoices
          </span>
        }
        description="Your usual monthly (or weekly, quarterly, yearly) invoices. Each period a draft is made for you to review; nothing is issued or sent automatically."
        actions={
          <Button variant="primary" onClick={() => setEditing('new')}>
            <Plus className="size-3.5" aria-hidden /> New schedule
          </Button>
        }
      />
      <PageBody className="grid max-w-4xl gap-5">
        <DraftsToReview />
        {list.isPending ? (
          <LoaderCircle className="size-5 animate-spin text-ink-muted" aria-label="Loading" />
        ) : list.isError ? (
          <FormError>Schedules could not be loaded: {errorMessage(list.error)}</FormError>
        ) : items?.length === 0 ? (
          <EmptyState title="No recurring invoices yet">
            Open an invoice and choose “Make recurring”, or create a schedule from scratch.
          </EmptyState>
        ) : (
          <ul className="grid gap-3" aria-label="Recurring schedules">
            {items?.map((s) => (
              <ScheduleCard key={s.id} schedule={s} onEdit={() => setEditing(s)} />
            ))}
          </ul>
        )}
      </PageBody>
      {editing && (
        <ScheduleDialog
          schedule={editing === 'new' ? undefined : editing}
          onClose={() => setEditing(null)}
          onSaved={() => setEditing(null)}
        />
      )}
    </>
  );
}

function ScheduleCard({ schedule: s, onEdit }: { schedule: RecurringSchedule; onEdit: () => void }) {
  const qc = useQueryClient();
  const [error, setError] = useState<string>();
  const [busy, setBusy] = useState(false);
  async function act(fn: () => Promise<unknown>) {
    setBusy(true);
    setError(undefined);
    try {
      await fn();
      await invalidateRecurring(qc);
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  }
  const next = nextRunText(s, formatDate) ?? (s.status !== 'ended' && s.projectEndDate ? 'No more drafts' : null);
  // Whichever comes first stops it.
  const ends = [s.endDate, s.projectEndDate].filter((d): d is string => !!d).sort()[0];
  return (
    <li
      className="grid gap-2 rounded-lg border border-line bg-panel px-4 py-3 text-[13px]"
      data-testid="recurring-schedule"
    >
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="grid gap-0.5">
          <div className="flex items-center gap-2">
            <span className="font-semibold">{s.name}</span>
            <Badge tone={statusTone[s.status]}>{statusLabel[s.status]}</Badge>
          </div>
          <span className="text-ink-muted">
            {s.clientName} · {s.description} · {s.billTime ? 'Unbilled hours' : formatMoney(s.total, s.currency)}
          </span>
          <span className="text-ink-muted">
            {[next, runsText(s), ends ? `ends ${formatDate(ends)}` : null].filter(Boolean).join(' · ')}
          </span>
        </div>
        <div className="flex flex-wrap gap-1.5">
          {s.status !== 'ended' &&
            (s.projectId ? (
              <Link
                to="/projects/$projectId"
                params={{ projectId: s.projectId }}
                className={buttonVariants({ size: 'sm' })}
              >
                Edit on project
              </Link>
            ) : (
              <Button size="sm" onClick={onEdit} disabled={busy}>
                Edit
              </Button>
            ))}
          {s.status === 'active' && (
            <Button size="sm" onClick={() => void act(() => pauseRecurringSchedule(s.id))} disabled={busy}>
              Pause
            </Button>
          )}
          {s.status === 'paused' && (
            <Button size="sm" onClick={() => void act(() => resumeRecurringSchedule(s.id))} disabled={busy}>
              Resume
            </Button>
          )}
          {s.status !== 'ended' && (
            <Button
              size="sm"
              variant="ghost"
              onClick={() => {
                if (window.confirm(`End “${s.name}”? No more drafts will be made. Drafts already made stay.`))
                  void act(() => endRecurringSchedule(s.id));
              }}
              disabled={busy}
            >
              End
            </Button>
          )}
        </div>
      </div>
      {s.status !== 'ended' && s.nextLinePreview.length > 0 && (
        <p className="text-[12px] text-ink-muted">Next draft’s first line: “{s.nextLinePreview[0]}”</p>
      )}
      {s.lastError && (
        <p role="alert" className="text-[12px] text-danger">
          The last draft couldn’t be made: {s.lastError}. It will be tried again.
        </p>
      )}
      {s.runs.length > 0 && (
        <details>
          <summary className="cursor-pointer text-[12px] text-ink-muted">Drafts made ({s.runs.length})</summary>
          <ul className="mt-1 grid gap-0.5 text-[12px]">
            {s.runs.map((r) => (
              <li key={r.id} className="flex gap-2">
                <span className="tabular-nums">
                  {formatDate(r.periodStart)} – {formatDate(r.periodEnd)}
                </span>
                {r.invoiceId ? (
                  <Link
                    to="/invoices/$invoiceId"
                    params={{ invoiceId: r.invoiceId }}
                    className="text-accent hover:underline"
                  >
                    {r.invoiceNumber ?? 'Draft'}
                    {r.invoiceStatus === 'void' && ' (void)'}
                  </Link>
                ) : (
                  <span className="text-ink-muted">Draft deleted</span>
                )}
              </li>
            ))}
          </ul>
        </details>
      )}
      <FormError>{error}</FormError>
    </li>
  );
}
