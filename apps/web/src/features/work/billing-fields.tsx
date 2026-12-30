import type { RecurringSchedule } from '@invoice-studio/api-client';
import { Select } from '@/components/ui/controls';
import { FormField, TextInput } from '@/components/ui/form';
import { PastDrafts } from '@/features/recurring/past-drafts';
import { ProfileSelect } from '@/features/recurring/profile-select';
import { type BillingForm, type BillingMode, type BillingUnit, retimed } from './billing-model';

const units: { value: BillingUnit; label: string }[] = [
  { value: 'daily', label: 'days' },
  { value: 'weekly', label: 'weeks' },
  { value: 'monthly', label: 'months' },
  { value: 'yearly', label: 'years' },
];

/** How a project is invoiced. Drafts only: nothing is issued or sent. */
export function BillingFields({
  value: f,
  onChange,
  errors,
  severalLines,
  schedule,
}: {
  value: BillingForm;
  onChange: (f: BillingForm) => void;
  errors: Record<string, string>;
  severalLines: boolean;
  schedule?: RecurringSchedule;
}) {
  const set = <K extends keyof BillingForm>(k: K, v: BillingForm[K]) => onChange({ ...f, [k]: v });
  return (
    <fieldset className="grid gap-3">
      <legend className="mb-1 text-[13px] font-medium">Billing</legend>
      <FormField
        label="Invoice this project"
        help={
          f.mode === 'time'
            ? 'Each draft takes the unbilled time logged up to that day.'
            : f.mode === 'fixed'
              ? 'Each period a draft is made with this amount.'
              : 'You make invoices yourself.'
        }
      >
        <Select value={f.mode} onChange={(e) => set('mode', e.target.value as BillingMode)}>
          <option value="off">Not automatically</option>
          <option value="time">Hours I log, at their rate</option>
          <option value="fixed">A fixed amount</option>
        </Select>
      </FormField>
      {f.mode !== 'off' && (
        <div className="grid gap-3 sm:grid-cols-2">
          <FormField label="Every" error={errors.interval ?? errors.frequency}>
            <div className="flex gap-2">
              <TextInput
                aria-label="Bill every"
                inputMode="numeric"
                className="w-20"
                value={f.every}
                onChange={(e) => set('every', e.target.value)}
              />
              <Select
                aria-label="Billing unit"
                value={f.unit}
                onChange={(e) => set('unit', e.target.value as BillingUnit)}
              >
                {units.map((u) => (
                  <option key={u.value} value={u.value}>
                    {u.label}
                  </option>
                ))}
              </Select>
            </div>
          </FormField>
          <FormField
            label="First draft on"
            error={errors.startDate}
            help={f.mode === 'time' ? 'Empty: one period from today.' : 'Empty: today.'}
          >
            <TextInput type="date" value={f.startDate} onChange={(e) => set('startDate', e.target.value)} />
          </FormField>
        </div>
      )}
      {f.mode !== 'off' && (
        <ProfileSelect value={f.profileId} onChange={(v) => set('profileId', v)} error={errors.businessProfileId} />
      )}
      {f.mode !== 'off' && retimed(f, schedule) && (
        <PastDrafts
          rule={{
            frequency: f.unit,
            interval: Number(f.every) || undefined,
            startDate: f.startDate || undefined,
            // An unchanged start date keeps the day of the month chosen before.
            ...(schedule &&
              f.startDate === schedule.startDate && {
                dayOfMonth: schedule.dayOfMonth ?? undefined,
                lastDayOfMonth: schedule.lastDayOfMonth,
              }),
            scheduleId: schedule?.id,
          }}
          checked={f.backfill}
          onChange={(v) => set('backfill', v)}
        />
      )}
      {f.mode === 'fixed' &&
        (severalLines ? (
          <p className="text-[12px] text-ink-muted">
            This schedule has several lines. Change them under Invoices → Recurring.
          </p>
        ) : (
          <div className="grid gap-3 sm:grid-cols-[1fr_10rem]">
            <FormField label="Line on the invoice" error={errors['lines[0].description']}>
              <TextInput value={f.description} onChange={(e) => set('description', e.target.value)} maxLength={500} />
            </FormField>
            <FormField label="Amount" error={errors['lines[0].unitPrice']}>
              <TextInput
                inputMode="decimal"
                className="text-right"
                placeholder="0.00"
                value={f.amount}
                onChange={(e) => set('amount', e.target.value)}
              />
            </FormField>
          </div>
        ))}
    </fieldset>
  );
}
