import {
  createRecurringSchedule,
  createRecurringScheduleFromInvoice,
  type Invoice,
  type InvoiceLineInput,
  type RecurringSchedule,
  type RecurringScheduleInput,
  updateRecurringSchedule,
} from '@invoice-studio/api-client';
import { useQueryClient } from '@tanstack/react-query';
import { Plus, Trash2 } from 'lucide-react';
import { useState } from 'react';
import { Button, Select } from '@/components/ui/controls';
import { FormError, FormField, TextInput } from '@/components/ui/form';
import { Dialog } from '@/components/ui/page';
import { useClientOptions } from '@/features/invoices/pickers';
import { problemFields, todayISO } from '@/features/work/lib';
import { errorMessage } from '@/lib/api';
import { invalidateRecurring } from './cache';
import { newRule, placeholders, type RuleForm, ruleFromSchedule, toRuleInput } from './model';
import { PastDrafts } from './past-drafts';
import { ProfileSelect } from './profile-select';
import { RuleFields } from './rule-fields';

/** Where field errors can't be shown next to a field, list them under the form. */
function leftover(errors: Record<string, string>, shown: string[]): string[] {
  return Object.entries(errors)
    .filter(([k]) => !shown.some((s) => k === s || k.startsWith(`${s}[`)))
    .map(([k, v]) => `${k}: ${v}`);
}

const ruleKeys = ['frequency', 'interval', 'dayOfMonth', 'lastDayOfMonth', 'startDate', 'endDate', 'maxRuns'];

/** "Make recurring": a schedule that copies this invoice every period. */
export function MakeRecurringDialog({
  invoice,
  onClose,
  onCreated,
}: {
  invoice: Invoice;
  onClose: () => void;
  onCreated: (s: RecurringSchedule) => void;
}) {
  const qc = useQueryClient();
  const [rule, setRule] = useState<RuleForm>(() => newRule(todayISO()));
  const [name, setName] = useState('');
  const [backfill, setBackfill] = useState(false);
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [message, setMessage] = useState<string>();
  const [busy, setBusy] = useState(false);
  async function save() {
    setBusy(true);
    setMessage(undefined);
    try {
      const res = await createRecurringScheduleFromInvoice({
        invoiceId: invoice.id,
        name: name.trim() || undefined,
        ...toRuleInput(rule),
        backfillPast: backfill,
      });
      await invalidateRecurring(qc);
      onCreated(res.data as RecurringSchedule);
    } catch (err) {
      const fields = problemFields(err);
      setErrors(fields);
      const rest = leftover(fields, [...ruleKeys, 'name']);
      setMessage(Object.keys(fields).length && rest.length === 0 ? undefined : rest.join(' ') || errorMessage(err));
    } finally {
      setBusy(false);
    }
  }
  return (
    <Dialog
      open
      onClose={onClose}
      title="Make recurring"
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button variant="primary" onClick={() => void save()} disabled={busy}>
            Create schedule
          </Button>
        </>
      }
    >
      <form
        className="grid gap-4 text-[13px]"
        onSubmit={(e) => {
          e.preventDefault();
          void save();
        }}
      >
        <p className="text-ink-muted">
          Each period a new <strong className="text-ink">draft</strong> copying this invoice’s lines, rates, currency,
          taxes, discount and terms is made for you to review. Nothing is issued or sent automatically.
        </p>
        <FormField label="Name" error={errors.name} help={`Defaults to ${invoice.clientName} and the frequency.`}>
          <TextInput value={name} onChange={(e) => setName(e.target.value)} maxLength={200} />
        </FormField>
        <RuleFields rule={rule} onChange={setRule} errors={errors} />
        <PastDrafts rule={toRuleInput(rule)} checked={backfill} onChange={setBackfill} />
        <p className="text-[12px] text-ink-muted">
          Tip: write placeholders such as <code>{'{month} {year}'}</code> in a line description and they are filled in
          for each period. Edit the schedule afterwards to add them.
        </p>
        <FormError>{message}</FormError>
      </form>
    </Dialog>
  );
}

type LineRow = { key: number; description: string; quantity: string; unitPrice: string; rest: InvoiceLineInput };

let rowKey = 0;
const row = (l: Partial<InvoiceLineInput> = {}): LineRow => ({
  key: ++rowKey,
  description: l.description ?? '',
  quantity: l.quantity ?? '1',
  unitPrice: l.unitPrice ?? '',
  rest: { description: '', quantity: '1', unitPrice: '', ...l },
});

/**
 * A schedule made from scratch, or an existing one being edited. Editing keeps
 * everything this form doesn't show (taxes, discount, charges, notes…) and
 * never changes drafts already created.
 */
export function ScheduleDialog({
  schedule,
  defaultClient,
  onClose,
  onSaved,
}: {
  schedule?: RecurringSchedule;
  defaultClient?: string;
  onClose: () => void;
  onSaved: (s: RecurringSchedule) => void;
}) {
  const qc = useQueryClient();
  const clients = useClientOptions();
  const [clientId, setClientId] = useState(schedule?.clientId ?? defaultClient ?? '');
  const [name, setName] = useState(schedule?.name ?? '');
  const [rule, setRule] = useState<RuleForm>(() => (schedule ? ruleFromSchedule(schedule) : newRule(todayISO())));
  const [lines, setLines] = useState<LineRow[]>(() =>
    schedule?.lines.length ? schedule.lines.map((l) => row(l)) : [row({ description: 'Retainer {month} {year}' })],
  );
  const [backfill, setBackfill] = useState(false);
  const [profileId, setProfileId] = useState(schedule?.businessProfileId ?? '');
  // Past periods only come into it for a new schedule or one being re-timed.
  const retimed =
    !schedule || JSON.stringify(toRuleInput(rule)) !== JSON.stringify(toRuleInput(ruleFromSchedule(schedule)));
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [message, setMessage] = useState<string>();
  const [busy, setBusy] = useState(false);
  const setLine = (key: number, patch: Partial<LineRow>) =>
    setLines((ls) => ls.map((l) => (l.key === key ? { ...l, ...patch } : l)));

  function input(): RecurringScheduleInput {
    const base: RecurringScheduleInput = {
      clientId,
      name: name.trim() || undefined,
      ...toRuleInput(rule),
      backfillPast: retimed && backfill,
      businessProfileId: profileId || undefined,
      lines: lines.map((l) => ({
        ...l.rest,
        description: l.description.trim(),
        quantity: l.quantity.trim(),
        unitPrice: l.unitPrice.trim(),
      })),
    };
    if (!schedule) return base;
    return {
      ...base,
      currency: schedule.clientId === clientId ? schedule.currency : undefined,
      title: schedule.title,
      reference: schedule.reference,
      notes: schedule.notes,
      footer: schedule.footer,
      templateId: schedule.templateId,
      taxBase: schedule.taxBase,
      discount: schedule.discount,
      paymentTermsDays: schedule.paymentTermsDays,
      taxes: schedule.taxes,
      charges: schedule.charges,
    };
  }

  async function save() {
    setBusy(true);
    setMessage(undefined);
    try {
      const res = schedule
        ? await updateRecurringSchedule(schedule.id, input())
        : await createRecurringSchedule(input());
      await invalidateRecurring(qc);
      onSaved(res.data as RecurringSchedule);
    } catch (err) {
      const fields = problemFields(err);
      setErrors(fields);
      const rest = leftover(fields, [...ruleKeys, 'name', 'clientId', 'lines']);
      setMessage(Object.keys(fields).length && rest.length === 0 ? undefined : rest.join(' ') || errorMessage(err));
    } finally {
      setBusy(false);
    }
  }

  return (
    <Dialog
      open
      onClose={onClose}
      className="max-w-2xl"
      title={schedule ? `Edit ${schedule.name}` : 'New recurring invoice'}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button variant="primary" onClick={() => void save()} disabled={busy}>
            {schedule ? 'Save schedule' : 'Create schedule'}
          </Button>
        </>
      }
    >
      <form
        className="grid gap-4 text-[13px]"
        onSubmit={(e) => {
          e.preventDefault();
          void save();
        }}
      >
        <div className="grid gap-3 sm:grid-cols-2">
          <FormField label="Client" error={errors.clientId}>
            <Select value={clientId} onChange={(e) => setClientId(e.target.value)}>
              <option value="">Choose a client</option>
              {clients.data?.map((c) => (
                <option key={c.id} value={c.id}>
                  {c.name}
                </option>
              ))}
            </Select>
          </FormField>
          <FormField label="Name" error={errors.name}>
            <TextInput
              value={name}
              onChange={(e) => setName(e.target.value)}
              maxLength={200}
              placeholder="Monthly retainer"
            />
          </FormField>
        </div>
        <ProfileSelect value={profileId} onChange={setProfileId} error={errors.businessProfileId} />
        <RuleFields rule={rule} onChange={setRule} errors={errors} />
        {retimed && (
          <PastDrafts
            rule={{ ...toRuleInput(rule), scheduleId: schedule?.id }}
            checked={backfill}
            onChange={setBackfill}
          />
        )}
        <fieldset className="grid gap-2">
          <legend className="mb-1 text-[12px] font-medium">Lines on each draft</legend>
          {lines.map((l, i) => (
            <div key={l.key} className="grid grid-cols-[1fr_70px_100px_28px] items-start gap-2">
              <FormField label="Description" error={errors[`lines[${i}].description`]}>
                <TextInput
                  aria-label={`Line ${i + 1} description`}
                  value={l.description}
                  onChange={(e) => setLine(l.key, { description: e.target.value })}
                />
              </FormField>
              <FormField label="Qty" error={errors[`lines[${i}].quantity`]}>
                <TextInput
                  aria-label={`Line ${i + 1} quantity`}
                  inputMode="decimal"
                  className="tabular-nums"
                  value={l.quantity}
                  onChange={(e) => setLine(l.key, { quantity: e.target.value })}
                />
              </FormField>
              <FormField label="Price" error={errors[`lines[${i}].unitPrice`]}>
                <TextInput
                  aria-label={`Line ${i + 1} price`}
                  inputMode="decimal"
                  className="tabular-nums"
                  value={l.unitPrice}
                  onChange={(e) => setLine(l.key, { unitPrice: e.target.value })}
                />
              </FormField>
              <Button
                variant="ghost"
                size="icon"
                className="mt-6"
                aria-label={`Remove line ${i + 1}`}
                disabled={lines.length === 1}
                onClick={() => setLines((ls) => ls.filter((x) => x.key !== l.key))}
              >
                <Trash2 className="size-3.5" />
              </Button>
            </div>
          ))}
          {errors.lines && <FormError>{errors.lines}</FormError>}
          <div>
            <Button size="sm" onClick={() => setLines((ls) => [...ls, row()])}>
              <Plus className="size-3.5" aria-hidden /> Add line
            </Button>
          </div>
          <p className="text-[12px] text-ink-muted">
            Placeholders:{' '}
            {placeholders.map((p) => (
              <code key={p} className="mr-1">
                {p}
              </code>
            ))}{' '}
            — filled in per period, in the business profile’s language. Prices are copied exactly.
          </p>
        </fieldset>
        <FormError>{message}</FormError>
      </form>
    </Dialog>
  );
}
