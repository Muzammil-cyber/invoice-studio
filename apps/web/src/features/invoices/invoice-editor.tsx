import {
  deleteInvoice,
  getGetInvoiceQueryKey,
  type Invoice,
  issueInvoice,
  useListCurrencies,
  useListTemplates,
} from '@invoice-studio/api-client';
import { useQueryClient } from '@tanstack/react-query';
import { Link, useNavigate } from '@tanstack/react-router';
import { ChevronLeft, Plus, Trash2, X } from 'lucide-react';
import { type ReactNode, useState } from 'react';
import { Button, Segmented, Select } from '@/components/ui/controls';
import { FormError, FormField, TextArea, TextInput } from '@/components/ui/form';
import { Dialog } from '@/components/ui/page';
import { ReviewDraftButton, WriteLinesButton } from '@/features/ai/invoice-assistant';
import { InvoiceSourcesPanel } from '@/features/work/links';
import { errorMessage, unwrap } from '@/lib/api';
import { formatMoney } from '@/lib/format';
import { invalidateInvoices, type SaveState, useAutosave } from './autosave';
import { type DiscountKind, type FormState, fromInvoice, newKey, patch, type TaxBase } from './form-state';
import { InvoiceDesk } from './invoice-preview';
import { LineItemsEditor } from './line-items';
import { useClientOptions, useProfileOptions } from './pickers';

const saveLabels: Record<SaveState, string> = {
  saved: 'Saved',
  pending: 'Unsaved changes',
  saving: 'Saving…',
  invalid: 'Not saved: fix the highlighted fields',
  failed: 'Not saved',
};

/** The draft editor: the form on the left, the live invoice on the desk to the right. */
export function InvoiceEditor({ invoice }: { invoice: Invoice }) {
  const [form, setForm] = useState<FormState>(() => fromInvoice(invoice));
  const { server, state, errors, message, amounts, flush } = useAutosave(invoice, form);
  const [dialog, setDialog] = useState<'issue' | 'delete' | null>(null);
  const set = <K extends keyof FormState>(key: K, value: FormState[K]) => setForm((f) => ({ ...f, [key]: value }));

  return (
    <div className="grid h-full min-h-0 grid-rows-[48px_minmax(0,1fr)] overflow-hidden lg:grid-cols-[minmax(560px,640px)_minmax(0,1fr)]">
      <header className="flex items-center gap-3 border-b border-line bg-chrome px-4 lg:col-span-2">
        <Link to="/invoices" className="flex items-center gap-1 text-[13px] text-ink-muted hover:text-ink">
          <ChevronLeft className="size-4" /> Invoices
        </Link>
        <h1 className="text-[14px] font-semibold">Draft invoice</h1>
        <span
          role="status"
          className={
            state === 'invalid' || state === 'failed' ? 'text-[12px] text-danger' : 'text-[12px] text-ink-muted'
          }
        >
          {saveLabels[state]}
        </span>
        <div className="flex-1" />
        <Button variant="ghost" onClick={() => setDialog('delete')}>
          <Trash2 className="size-3.5" /> Delete draft
        </Button>
        <ReviewDraftButton
          invoiceId={server.id}
          beforeReview={flush}
          onApplySuggestion={(i, description) =>
            set(
              'lines',
              form.lines.map((l, j) => (j === i ? { ...l, description } : l)),
            )
          }
        />
        <Button onClick={() => void flush()} disabled={state === 'saving'}>
          Save
        </Button>
        <Button variant="primary" onClick={() => setDialog('issue')} disabled={!server.lines.length}>
          Issue invoice
        </Button>
      </header>

      <div className="min-h-0 overflow-y-auto border-r border-line bg-chrome">
        <div className="grid gap-6 px-5 py-5">
          {message && <FormError>{message}</FormError>}
          <InvoiceSourcesPanel invoiceId={server.id} />
          <PartiesSection form={form} invoice={server} set={set} errors={errors} />
          <DetailsSection form={form} set={set} errors={errors} />

          <Section
            title="Line items"
            aside={
              <WriteLinesButton
                invoiceId={server.id}
                currency={form.currency}
                lines={form.lines}
                onApply={(lines) => set('lines', lines)}
              />
            }
          >
            <LineItemsEditor
              lines={form.lines}
              onChange={(lines) => set('lines', lines)}
              amounts={Object.fromEntries(
                Object.entries(amounts).map(([k, v]) => [k, formatMoney(v, server.currency)]),
              )}
              errors={errors}
            />
            {errors.lines && <p className="text-[12px] text-danger">{errors.lines}</p>}
          </Section>

          <AdjustmentsSection form={form} set={set} errors={errors} currency={server.currency} />
          <Totals invoice={server} />

          <Section title="Notes and footer">
            <FormField label="Notes" help="Printed under the line items." error={errors.notes}>
              <TextArea value={form.notes ?? ''} onChange={(e) => set('notes', e.target.value)} rows={3} />
            </FormField>
            <FormField label="Footer" error={errors.footer}>
              <TextInput value={form.footer ?? ''} onChange={(e) => set('footer', e.target.value)} />
            </FormField>
          </Section>
        </div>
      </div>

      <div className="hidden min-h-0 overflow-y-auto lg:block">
        <InvoiceDesk id={server.id} version={server.updatedAt} />
      </div>

      <IssueDialog open={dialog === 'issue'} invoice={server} flush={flush} onClose={() => setDialog(null)} />
      <DeleteDialog open={dialog === 'delete'} invoice={server} onClose={() => setDialog(null)} />
    </div>
  );
}

/** A control without a visible label (it has an aria-label) and its error. */
function Cell({ error, children }: { error?: string; children: ReactNode }) {
  return (
    <div className="grid gap-1">
      {children}
      {error && <span className="text-[12px] text-danger">{error}</span>}
    </div>
  );
}

/** A captioned group for controls that carry their own labels, like Segmented. */
function Group({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="grid content-start gap-1.5">
      <span className="text-[12px] font-medium text-ink">{label}</span>
      <div>{children}</div>
    </div>
  );
}

type Setter = <K extends keyof FormState>(key: K, value: FormState[K]) => void;

function Section({ title, children, aside }: { title: string; children: ReactNode; aside?: ReactNode }) {
  return (
    <section className="grid gap-3">
      <div className="flex items-baseline justify-between">
        <h2 className="text-[13px] font-semibold">{title}</h2>
        {aside}
      </div>
      {children}
    </section>
  );
}

function PartiesSection({
  form,
  invoice,
  set,
  errors,
}: {
  form: FormState;
  invoice: Invoice;
  set: Setter;
  errors: Record<string, string>;
}) {
  const profiles = useProfileOptions();
  const clients = useClientOptions();
  // Keep the invoice's own profile and client selectable even if the lists can't load.
  const profileList = withCurrent(profiles.data, invoice.businessProfileId, invoice.businessName);
  const clientList = withCurrent(clients.data, invoice.clientId, invoice.clientName);
  return (
    <Section title="From and to">
      <div className="grid grid-cols-2 gap-3">
        <FormField
          label="Business profile"
          error={errors.businessProfileId}
          help={profiles.isError ? 'Profiles could not be loaded; the current one is kept.' : undefined}
        >
          <Select
            value={form.businessProfileId}
            onChange={(e) => set('businessProfileId', e.target.value)}
            aria-invalid={!!errors.businessProfileId}
          >
            {profileList.map((p) => (
              <option key={p.id} value={p.id}>
                {p.name}
              </option>
            ))}
          </Select>
        </FormField>
        <FormField
          label="Client"
          error={errors.clientId}
          help={clients.isError ? 'Clients could not be loaded; the current one is kept.' : undefined}
        >
          <Select
            value={form.clientId}
            onChange={(e) => set('clientId', e.target.value)}
            aria-invalid={!!errors.clientId}
          >
            {clientList.map((c) => (
              <option key={c.id} value={c.id}>
                {c.name}
              </option>
            ))}
          </Select>
        </FormField>
      </div>
    </Section>
  );
}

function withCurrent<T extends { id: string; name: string }>(list: T[] | undefined, id: string, name: string) {
  const items: { id: string; name: string }[] = list ?? [];
  return items.some((i) => i.id === id) ? items : [{ id, name }, ...items];
}

function DetailsSection({ form, set, errors }: { form: FormState; set: Setter; errors: Record<string, string> }) {
  const currencies = useListCurrencies();
  const templates = useListTemplates();
  const currencyList = currencies.data ? unwrap(currencies.data) : [];
  const templateList = templates.data ? unwrap(templates.data) : [];
  return (
    <Section title="Details">
      <div className="grid grid-cols-2 gap-3">
        <FormField label="Title" error={errors.title}>
          <TextInput value={form.title} placeholder="Invoice" onChange={(e) => set('title', e.target.value)} />
        </FormField>
        <FormField label="Reference" help="The client's PO number, if they gave one." error={errors.reference}>
          <TextInput value={form.reference} onChange={(e) => set('reference', e.target.value)} />
        </FormField>
        <FormField label="Issue date" help="Set again when you issue." error={errors.issueDate}>
          <TextInput
            type="date"
            value={form.issueDate}
            onChange={(e) => set('issueDate', e.target.value)}
            aria-invalid={!!errors.issueDate}
          />
        </FormField>
        <FormField label="Due date" error={errors.dueDate}>
          <TextInput
            type="date"
            value={form.dueDate}
            min={form.issueDate || undefined}
            onChange={(e) => set('dueDate', e.target.value)}
            aria-invalid={!!errors.dueDate}
          />
        </FormField>
        <FormField label="Currency" error={errors.currency}>
          <Select value={form.currency} onChange={(e) => set('currency', e.target.value)}>
            {!currencyList.some((c) => c.code === form.currency) && (
              <option value={form.currency}>{form.currency}</option>
            )}
            {currencyList.map((c) => (
              <option key={c.code} value={c.code}>
                {c.code} · {c.name}
              </option>
            ))}
          </Select>
        </FormField>
        <FormField label="Design" error={errors.templateId}>
          <Select value={form.templateId} onChange={(e) => set('templateId', e.target.value)}>
            {!templateList.some((t) => t.id === form.templateId) && (
              <option value={form.templateId}>{form.templateId}</option>
            )}
            {templateList.map((t) => (
              <option key={t.id} value={t.id}>
                {t.name}
              </option>
            ))}
          </Select>
        </FormField>
      </div>
    </Section>
  );
}

function AdjustmentsSection({
  form,
  set,
  errors,
  currency,
}: {
  form: FormState;
  set: Setter;
  errors: Record<string, string>;
  currency: string;
}) {
  return (
    <Section title="Discount, taxes and charges">
      <div className="grid grid-cols-[auto_minmax(0,160px)] items-end gap-3">
        <Group label="Discount">
          <Segmented<DiscountKind>
            label="Discount"
            value={form.discountKind}
            options={[
              { value: 'none', label: 'None' },
              { value: 'percent', label: 'Percent' },
              { value: 'fixed', label: `Amount (${currency})` },
            ]}
            onChange={(v) => set('discountKind', v)}
          />
        </Group>
        {form.discountKind !== 'none' && (
          <FormField
            label={form.discountKind === 'percent' ? 'Percent off' : 'Amount off'}
            error={errors['discount.value']}
          >
            <TextInput
              value={form.discountValue}
              inputMode="decimal"
              className="text-right"
              placeholder={form.discountKind === 'percent' ? '10' : '0.00'}
              onChange={(e) => set('discountValue', e.target.value)}
              aria-invalid={!!errors['discount.value']}
            />
          </FormField>
        )}
      </div>

      <div className="grid gap-2">
        <div className="text-[12px] font-medium">Taxes</div>
        {form.taxes.length === 0 && <p className="text-[12px] text-ink-muted">No tax on this invoice.</p>}
        {form.taxes.map((t, i) => (
          <div key={t.key} className="grid grid-cols-[minmax(0,1fr)_96px_auto] items-start gap-2">
            <Cell error={errors[`taxes.${t.key}.name`]}>
              <TextInput
                aria-label={`Tax ${i + 1} name`}
                placeholder="GST"
                value={t.name}
                onChange={(e) => set('taxes', patch(form.taxes, t.key, { name: e.target.value }))}
                aria-invalid={!!errors[`taxes.${t.key}.name`]}
              />
            </Cell>
            <Cell error={errors[`taxes.${t.key}.rate`]}>
              <div className="relative">
                <TextInput
                  aria-label={`Tax ${i + 1} rate, percent`}
                  inputMode="decimal"
                  className="pr-6 text-right"
                  placeholder="17"
                  value={t.rate}
                  onChange={(e) => set('taxes', patch(form.taxes, t.key, { rate: e.target.value }))}
                  aria-invalid={!!errors[`taxes.${t.key}.rate`]}
                />
                <span className="pointer-events-none absolute top-1.5 right-2 text-[13px] text-ink-muted">%</span>
              </div>
            </Cell>
            <Button
              variant="ghost"
              size="icon"
              aria-label={`Remove tax ${i + 1}`}
              className="mt-0.5"
              onClick={() =>
                set(
                  'taxes',
                  form.taxes.filter((x) => x.key !== t.key),
                )
              }
            >
              <X className="size-3.5" />
            </Button>
          </div>
        ))}
        <div>
          <Button size="sm" onClick={() => set('taxes', [...form.taxes, { key: newKey(), name: '', rate: '' }])}>
            <Plus className="size-3.5" /> Add tax
          </Button>
        </div>
        {form.taxes.length > 0 && form.discountKind !== 'none' && (
          <Group label="Charge tax on">
            <Segmented<TaxBase>
              label="Charge tax on"
              value={form.taxBase}
              options={[
                { value: 'after_discount', label: 'Amount after discount' },
                { value: 'before_discount', label: 'Full amount before discount' },
              ]}
              onChange={(v) => set('taxBase', v)}
            />
          </Group>
        )}
      </div>

      <div className="grid gap-2">
        <div className="text-[12px] font-medium">Charges</div>
        <p className="text-[12px] text-ink-muted">Courier, passed-on bank fees and the like. Charges aren't taxed.</p>
        {form.charges.map((c, i) => (
          <div key={c.key} className="grid grid-cols-[minmax(0,1fr)_120px_auto] items-start gap-2">
            <Cell error={errors[`charges.${c.key}.name`]}>
              <TextInput
                aria-label={`Charge ${i + 1} name`}
                placeholder="Courier"
                value={c.name}
                onChange={(e) => set('charges', patch(form.charges, c.key, { name: e.target.value }))}
                aria-invalid={!!errors[`charges.${c.key}.name`]}
              />
            </Cell>
            <Cell error={errors[`charges.${c.key}.amount`]}>
              <TextInput
                aria-label={`Charge ${i + 1} amount`}
                inputMode="decimal"
                className="text-right"
                placeholder="0.00"
                value={c.amount}
                onChange={(e) => set('charges', patch(form.charges, c.key, { amount: e.target.value }))}
                aria-invalid={!!errors[`charges.${c.key}.amount`]}
              />
            </Cell>
            <Button
              variant="ghost"
              size="icon"
              aria-label={`Remove charge ${i + 1}`}
              className="mt-0.5"
              onClick={() =>
                set(
                  'charges',
                  form.charges.filter((x) => x.key !== c.key),
                )
              }
            >
              <X className="size-3.5" />
            </Button>
          </div>
        ))}
        <div>
          <Button size="sm" onClick={() => set('charges', [...form.charges, { key: newKey(), name: '', amount: '' }])}>
            <Plus className="size-3.5" /> Add charge
          </Button>
        </div>
      </div>
    </Section>
  );
}

/** Totals exactly as the server calculated them on the last save. */
export function Totals({ invoice }: { invoice: Invoice }) {
  const m = (v: string) => formatMoney(v, invoice.currency);
  const rows: [string, string][] = [['Subtotal', m(invoice.subtotal)]];
  if (invoice.discount) {
    const label = invoice.discount.kind === 'percent' ? `Discount (${invoice.discount.value}%)` : 'Discount';
    rows.push([label, `−${m(invoice.discountTotal)}`]);
  }
  for (const t of invoice.taxes) rows.push([`${t.name} (${t.rate}%)`, m(t.amount)]);
  for (const c of invoice.charges) rows.push([c.name, m(c.amount)]);
  const paid = Number(invoice.amountPaid) > 0;
  return (
    <dl className="ml-auto grid w-full max-w-xs grid-cols-[1fr_auto] gap-x-6 gap-y-1 text-[13px]">
      {rows.map(([k, v]) => (
        <div key={k} className="contents">
          <dt className="text-ink-muted">{k}</dt>
          <dd className="text-right tabular-nums">{v}</dd>
        </div>
      ))}
      <dt className="mt-1 border-t border-line pt-2 font-semibold">Total</dt>
      <dd className="mt-1 border-t border-line pt-2 text-right font-semibold tabular-nums">{m(invoice.total)}</dd>
      {paid && (
        <>
          <dt className="text-ink-muted">Paid</dt>
          <dd className="text-right tabular-nums">−{m(invoice.amountPaid)}</dd>
          <dt className="font-semibold">Balance due</dt>
          <dd className="text-right font-semibold tabular-nums">{m(invoice.balance)}</dd>
        </>
      )}
    </dl>
  );
}

const todayISO = () => {
  const d = new Date();
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`;
};

function IssueDialog({
  open,
  invoice,
  flush,
  onClose,
}: {
  open: boolean;
  invoice: Invoice;
  flush: () => Promise<boolean>;
  onClose: () => void;
}) {
  const qc = useQueryClient();
  const [issueDate, setIssueDate] = useState(todayISO);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string>();
  // One key per dialog opening: a retried click can't issue twice.
  const [key] = useState(() => crypto.randomUUID());

  async function issue() {
    setBusy(true);
    setError(undefined);
    try {
      if (!(await flush())) {
        setError('The draft has problems that stop it from saving. Fix the highlighted fields, then issue it.');
        return;
      }
      const res = await issueInvoice(invoice.id, { issueDate }, { headers: { 'Idempotency-Key': key } });
      qc.setQueryData(getGetInvoiceQueryKey(invoice.id), res);
      await invalidateInvoices(qc);
      onClose();
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  }

  return (
    <Dialog
      open={open}
      onClose={onClose}
      title="Issue this invoice?"
      footer={
        <>
          <Button onClick={onClose}>Keep editing</Button>
          <Button variant="primary" onClick={() => void issue()} disabled={busy}>
            {busy ? 'Issuing…' : 'Issue invoice'}
          </Button>
        </>
      }
    >
      <div className="grid gap-4 text-[13px]">
        <p>
          Issuing gives the invoice its number and freezes it: issued invoices can't be edited. If something is wrong
          later, void it and create a corrected copy.
        </p>
        <p>
          {invoice.clientName} will owe <strong>{formatMoney(invoice.total, invoice.currency)}</strong>.
        </p>
        <FormField label="Issue date" help="The due date moves with it, keeping the same payment terms.">
          <TextInput type="date" value={issueDate} onChange={(e) => setIssueDate(e.target.value)} />
        </FormField>
        <FormError>{error}</FormError>
      </div>
    </Dialog>
  );
}

function DeleteDialog({ open, invoice, onClose }: { open: boolean; invoice: Invoice; onClose: () => void }) {
  const qc = useQueryClient();
  const navigate = useNavigate();
  const [error, setError] = useState<string>();
  const [busy, setBusy] = useState(false);
  async function remove() {
    setBusy(true);
    try {
      await deleteInvoice(invoice.id);
      qc.removeQueries({ queryKey: getGetInvoiceQueryKey(invoice.id) });
      await invalidateInvoices(qc);
      await navigate({ to: '/invoices' });
    } catch (err) {
      setError(errorMessage(err));
      setBusy(false);
    }
  }
  return (
    <Dialog
      open={open}
      onClose={onClose}
      title="Delete this draft?"
      footer={
        <>
          <Button onClick={onClose}>Cancel</Button>
          <Button
            variant="primary"
            className="bg-danger hover:bg-danger/90"
            onClick={() => void remove()}
            disabled={busy}
          >
            Delete draft
          </Button>
        </>
      }
    >
      <div className="grid gap-3 text-[13px]">
        <p>The draft for {invoice.clientName} and its line items will be deleted. This can't be undone.</p>
        <FormError>{error}</FormError>
      </div>
    </Dialog>
  );
}
