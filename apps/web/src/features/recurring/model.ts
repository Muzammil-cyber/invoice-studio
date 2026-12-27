// Recurring ("usual monthly") invoices: the schedule form's state and its
// mapping to the API. The server validates and computes the run dates.
import type {
  RecurringSchedule,
  RecurringScheduleFrequency,
  RecurringScheduleInput,
  RecurringScheduleStatus,
} from '@invoice-studio/api-client';

export type Frequency = RecurringScheduleFrequency;
/** The form's "Repeats" choice: a common cadence, or "every N units". */
export type Repeats = 'weekly' | 'monthly' | 'quarterly' | 'yearly' | 'custom';
export type Unit = Exclude<Frequency, 'quarterly'>;
export type EndKind = 'never' | 'date' | 'count';

/** When a schedule runs, as the user fills it in. Numbers stay strings until sent. */
export type RuleForm = {
  repeats: Repeats;
  /** Custom only: every `every` units. */
  every: string;
  unit: Unit;
  /** 'last' or a day number 1–31 as text. */
  day: string;
  startDate: string;
  end: EndKind;
  endDate: string;
  maxRuns: string;
};

export const repeatOptions: { value: Repeats; label: string }[] = [
  { value: 'weekly', label: 'Weekly' },
  { value: 'monthly', label: 'Monthly' },
  { value: 'quarterly', label: 'Every 3 months' },
  { value: 'yearly', label: 'Yearly' },
  { value: 'custom', label: 'Custom…' },
];

export const unitOptions: { value: Unit; label: string }[] = [
  { value: 'daily', label: 'days' },
  { value: 'weekly', label: 'weeks' },
  { value: 'monthly', label: 'months' },
  { value: 'yearly', label: 'years' },
];

/** The API frequency behind the form's choice. */
export function frequencyOf(r: RuleForm): Frequency {
  return r.repeats === 'custom' ? r.unit : r.repeats;
}

/** Day and week schedules follow the start date; the others run on a day of the month. */
export function usesDayOfMonth(r: RuleForm): boolean {
  const f = frequencyOf(r);
  return f !== 'daily' && f !== 'weekly';
}

export const statusLabel: Record<RecurringScheduleStatus, string> = {
  active: 'Active',
  paused: 'Paused',
  ended: 'Ended',
};

export const statusTone: Record<RecurringScheduleStatus, 'accent' | 'warn' | 'neutral'> = {
  active: 'accent',
  paused: 'warn',
  ended: 'neutral',
};

/** The placeholders line descriptions may use; the server fills them in per period. */
export const placeholders = ['{month}', '{year}', '{quarter}', '{period_start}', '{period_end}', '{date}'];

/** A new rule: monthly on the 1st, starting on the given date. */
export function newRule(startDate: string): RuleForm {
  return {
    repeats: 'monthly',
    every: '4',
    unit: 'weekly',
    day: '1',
    startDate,
    end: 'never',
    endDate: '',
    maxRuns: '',
  };
}

/** The rule fields of a saved schedule. */
export function ruleFromSchedule(s: RecurringSchedule): RuleForm {
  const custom = s.frequency === 'daily' || s.interval > 1;
  return {
    repeats: custom ? 'custom' : (s.frequency as Repeats),
    every: custom ? String(s.interval) : '4',
    unit: custom ? (s.frequency as Unit) : 'weekly',
    day: s.lastDayOfMonth ? 'last' : String(s.dayOfMonth ?? Number(s.startDate.slice(8, 10))),
    startDate: s.startDate,
    end: s.endDate ? 'date' : s.maxRuns ? 'count' : 'never',
    endDate: s.endDate ?? '',
    maxRuns: s.maxRuns ? String(s.maxRuns) : '',
  };
}

type RuleInput = Pick<
  RecurringScheduleInput,
  'frequency' | 'interval' | 'dayOfMonth' | 'lastDayOfMonth' | 'startDate' | 'endDate' | 'maxRuns'
>;

/** The API fields for a rule. Day and week schedules follow the start date, so no day is sent. */
export function toRuleInput(r: RuleForm): RuleInput {
  const out: RuleInput = { frequency: frequencyOf(r) };
  // Not a whole number: send 0 so the server explains the allowed range.
  if (r.repeats === 'custom') out.interval = /^\d+$/.test(r.every.trim()) ? Number(r.every.trim()) : 0;
  if (r.startDate) out.startDate = r.startDate;
  if (usesDayOfMonth(r)) {
    if (r.day === 'last') out.lastDayOfMonth = true;
    else if (/^\d+$/.test(r.day)) out.dayOfMonth = Number(r.day);
  }
  if (r.end === 'date' && r.endDate) out.endDate = r.endDate;
  // Not a whole number: send 0 so the server explains the allowed range.
  if (r.end === 'count') out.maxRuns = /^\d+$/.test(r.maxRuns.trim()) ? Number(r.maxRuns.trim()) : 0;
  return out;
}

/** "Next: 1 Apr 2027 (covers 1–30 Apr)" style summary pieces, or null when ended. */
export function nextRunText(s: RecurringSchedule, fmt: (iso: string) => string): string | null {
  if (!s.nextRunDate) return null;
  if (s.status === 'paused') return `Paused · would run ${fmt(s.nextRunDate)}`;
  return `Next draft ${fmt(s.nextRunDate)}`;
}

/** "3 drafts made" / "3 of 12 drafts made". */
export function runsText(s: RecurringSchedule): string {
  const noun = (n: number) => (n === 1 ? 'draft' : 'drafts');
  if (s.maxRuns) return `${s.runsCreated} of ${s.maxRuns} ${noun(s.maxRuns)} made`;
  return `${s.runsCreated} ${noun(s.runsCreated)} made`;
}
