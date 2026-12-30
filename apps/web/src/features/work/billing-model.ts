// A project's billing: the form's state and its mapping to the recurring
// schedule behind it. Client, currency and payment terms are not asked for
// here: the server takes them from the project.
import type { RecurringSchedule, RecurringScheduleInput } from '@invoice-studio/api-client';
import { todayISO } from './lib';

export type BillingMode = 'off' | 'time' | 'fixed';
export type BillingUnit = 'daily' | 'weekly' | 'monthly' | 'yearly';

export type BillingForm = {
  mode: BillingMode;
  every: string;
  unit: BillingUnit;
  /** Empty means "decide when saving" (see firstDraftDate). */
  startDate: string;
  /** Also make drafts for periods before today; only offered for a past start date. */
  backfill: boolean;
  /** Business profile to invoice from; empty means the default. */
  profileId: string;
  /** Fixed mode with a single line: what it says and costs. */
  description: string;
  amount: string;
};

/** The project's schedule that is still running or paused, if any. */
export function liveSchedule(schedules: RecurringSchedule[], projectId: string): RecurringSchedule | undefined {
  return schedules.find((s) => s.projectId === projectId && s.status !== 'ended');
}

export function billingForm(s?: RecurringSchedule): BillingForm {
  if (!s) {
    return {
      mode: 'off',
      every: '1',
      unit: 'monthly',
      startDate: '',
      backfill: false,
      profileId: '',
      description: 'Retainer {month} {year}',
      amount: '',
    };
  }
  const quarterly = s.frequency === 'quarterly';
  return {
    mode: s.billTime ? 'time' : 'fixed',
    every: String(quarterly ? 3 : s.interval),
    unit: quarterly ? 'monthly' : (s.frequency as BillingUnit),
    startDate: s.startDate,
    backfill: false,
    profileId: s.businessProfileId,
    description: s.lines[0]?.description ?? '',
    amount: s.lines[0]?.unitPrice ?? '',
  };
}

/** Schedules with several lines are edited under Invoices → Recurring. */
export const hasSeveralLines = (s?: RecurringSchedule) => !!s && !s.billTime && s.lines.length > 1;

const addPeriod = (iso: string, every: number, unit: BillingUnit): string => {
  const d = new Date(`${iso}T00:00:00Z`);
  if (unit === 'daily') d.setUTCDate(d.getUTCDate() + every);
  else if (unit === 'weekly') d.setUTCDate(d.getUTCDate() + 7 * every);
  else {
    const day = d.getUTCDate();
    d.setUTCDate(1);
    d.setUTCMonth(d.getUTCMonth() + every * (unit === 'yearly' ? 12 : 1));
    const last = new Date(Date.UTC(d.getUTCFullYear(), d.getUTCMonth() + 1, 0)).getUTCDate();
    d.setUTCDate(Math.min(day, last));
  }
  return d.toISOString().slice(0, 10);
};

/**
 * The first draft's date when the owner leaves it empty: a fixed amount starts
 * today; hours are billed after the first period, once there is time to bill.
 */
export function firstDraftDate(f: BillingForm, today: string): string {
  if (f.startDate) return f.startDate;
  const every = Number(f.every);
  return f.mode === 'time' && every > 0 ? addPeriod(today, every, f.unit) : today;
}

/** Whether saving would set the schedule's dates anew. */
export function retimed(f: BillingForm, current?: RecurringSchedule): boolean {
  if (!current) return true;
  const was = billingForm(current);
  return f.every !== was.every || f.unit !== was.unit || f.startDate !== was.startDate;
}

/** The schedule to save for a project. Editing keeps what this form doesn't show. */
export function scheduleInput(
  f: BillingForm,
  project: { id: string; clientId: string; name: string },
  current?: RecurringSchedule,
  today: string = todayISO(),
): RecurringScheduleInput {
  const startDate = firstDraftDate(f, today);
  const lines = hasSeveralLines(current)
    ? current?.lines
    : [
        {
          ...current?.lines[0],
          description: f.description.trim(),
          quantity: current?.lines[0]?.quantity ?? '1',
          unitPrice: f.amount.trim(),
        },
      ];
  return {
    ...(current && {
      title: current.title,
      reference: current.reference,
      notes: current.notes,
      footer: current.footer,
      templateId: current.templateId,
      taxBase: current.taxBase,
      discount: current.discount,
      taxes: current.taxes,
      charges: current.charges,
      endDate: current.endDate ?? undefined,
      maxRuns: current.maxRuns ?? undefined,
      // An unchanged start date keeps the day of the month chosen before.
      ...(startDate === current.startDate && {
        dayOfMonth: current.dayOfMonth ?? undefined,
        lastDayOfMonth: current.lastDayOfMonth,
      }),
    }),
    businessProfileId: f.profileId || undefined,
    name: current?.name ?? project.name,
    clientId: project.clientId,
    projectId: project.id,
    billTime: f.mode === 'time',
    frequency: f.unit,
    // Not a whole number: send 0 so the server explains the allowed range.
    interval: /^\d+$/.test(f.every.trim()) ? Number(f.every.trim()) : 0,
    startDate,
    backfillPast: retimed(f, current) && f.backfill,
    lines: f.mode === 'time' ? [] : lines,
  };
}

const unitName: Record<string, string> = { daily: 'day', weekly: 'week', monthly: 'month', yearly: 'year' };

/** "every 4 weeks", "every month". */
export function cadence(s: Pick<RecurringSchedule, 'frequency' | 'interval'>): string {
  if (s.frequency === 'quarterly') return 'every 3 months';
  const unit = unitName[s.frequency] ?? s.frequency;
  return s.interval === 1 ? `every ${unit}` : `every ${s.interval} ${unit}s`;
}
