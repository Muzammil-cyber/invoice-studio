import {
  ApiError,
  acceptEstimate,
  archiveEstimate,
  convertEstimate,
  declineEstimate,
  deleteEstimate,
  type Estimate,
  type EstimateConvertResult,
  expireEstimate,
  getGetEstimateQueryKey,
  reopenEstimate,
  sendEstimate,
  updateEstimate,
  useGetEstimate,
  useListCurrencies,
  useListTemplates,
} from '@invoice-studio/api-client';
import { useQueryClient } from '@tanstack/react-query';
import { createFileRoute, Link, useNavigate } from '@tanstack/react-router';
import { ChevronLeft, Download, Trash2 } from 'lucide-react';
import { type ReactNode, useEffect, useRef, useState } from 'react';
import { Button, Select } from '@/components/ui/controls';
import { FormError, FormField, TextArea, TextInput } from '@/components/ui/form';
import { Dialog, PageBody } from '@/components/ui/page';
import { type FormState, fieldErrors, newKey, patch } from '@/features/invoices/form-state';
import { LineItemsEditor } from '@/features/invoices/line-items';
import { downloadEstimatePDF, EstimateDesk } from '@/features/work/estimate-preview';
import { toEstimateInput } from '@/features/work/lib';
import { EstimateStatusBadge, Loading, useInvalidateWork, useProjectOptions } from '@/features/work/shared';
import { errorMessage, unwrap } from '@/lib/api';
import { formatDate, formatMoney } from '@/lib/format';

export const Route = createFileRoute('/estimates/$estimateId')({ component: Page });

function Page() {
  const { estimateId } = Route.useParams();
  const q = useGetEstimate(estimateId);
  if (q.isError) {
    return (
      <PageBody className="grid justify-items-start gap-3 text-[13px]">
        <p>{q.error instanceof ApiError && q.error.status === 404 ? 'Estimate not found.' : errorMessage(q.error)}</p>
        <Link to="/estimates" className="text-accent hover:underline">
          Back to estimates
        </Link>
      </PageBody>
    );
  }
  if (!q.data) {
    return (
      <PageBody>
        <Loading label="Loading estimate…" />
      </PageBody>
    );
  }
  return <EstimateEditor key={estimateId} initial={unwrap(q.data)} />;
}

function fromEstimate(e: Estimate): FormState {
  return {
    businessProfileId: e.businessProfileId,
    clientId: e.clientId,
    currency: e.currency,
    issueDate: e.issueDate,
    dueDate: e.validUntil,
    title: e.title,
    reference: e.reference,
    notes: e.notes,
    footer: e.footer,
    templateId: e.templateId,
    discountKind: e.discount?.kind ?? 'none',
    discountValue: e.discount?.value ?? '',
    taxBase: e.taxBase,
    lines: e.lines.length
      ? e.lines.map((l) => ({
          key: newKey(),
          description: l.description,
          details: l.details,
          quantity: l.quantity,
          unit: l.unit,
          unitPrice: l.unitPrice,
        }))
      : [{ key: newKey(), description: '', details: '', quantity: '1', unit: '', unitPrice: '' }],
    taxes: e.taxes.map((t) => ({ key: newKey(), name: t.name, rate: t.rate })),
    charges: e.charges.map((c) => ({ key: newKey(), name: c.name, amount: c.amount })),
  };
}

function EstimateEditor({ initial }: { initial: Estimate }) {
  const qc = useQueryClient();
  const navigate = useNavigate();
  const invalidate = useInvalidateWork();
  const [est, setEst] = useState(initial);
  const [form, setForm] = useState(() => fromEstimate(initial));
  const [projectId, setProjectId] = useState(initial.projectId ?? '');
  const [lineKeys, setLineKeys] = useState<string[]>(() => form.lines.map((l) => l.key));
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [message, setMessage] = useState<string>();
  const [busy, setBusy] = useState<string | null>(null);
  const [dirty, setDirty] = useState(false);
  const [saving, setSaving] = useState(false);
  const [deleting, setDeleting] = useState(false);
  // Set once the draft is being deleted, so a pending autosave doesn't recreate work.
  const deleted = useRef(false);
  // Bumped on every edit, so a save that finishes after newer edits doesn't mark them saved.
  const revision = useRef(0);
  const inflight = useRef<Promise<boolean> | null>(null);
  const set = <K extends keyof FormState>(k: K, v: FormState[K]) => {
    setForm((f) => ({ ...f, [k]: v }));
    revision.current += 1;
    setDirty(true);
  };

  const store = async (e: Estimate) => {
    setEst(e);
    qc.setQueryData(getGetEstimateQueryKey(e.id), { data: e, status: 200, headers: new Headers() });
    await invalidate();
  };

  async function save(): Promise<boolean> {
    // One request at a time: wait for a save already in flight, then send the latest form.
    while (inflight.current) await inflight.current;
    const run = doSave();
    inflight.current = run;
    try {
      return await run;
    } finally {
      inflight.current = null;
    }
  }

  async function doSave(): Promise<boolean> {
    const { input, lineKeys: keys } = toEstimateInput(latest.current.form, latest.current.projectId);
    const rev = revision.current;
    setSaving(true);
    setMessage(undefined);
    try {
      const e = unwrap(await updateEstimate(est.id, input));
      setLineKeys(keys);
      setErrors({});
      if (revision.current === rev) setDirty(false);
      await store(e);
      return true;
    } catch (err) {
      if (err instanceof ApiError && err.status === 422 && err.problem?.errors?.length) {
        setErrors(fieldErrors(err.problem, form, keys));
      } else {
        setMessage(errorMessage(err));
      }
      return false;
    } finally {
      setSaving(false);
    }
  }

  const latest = useRef({ form, projectId });
  latest.current = { form, projectId };

  // Autosave shortly after each change, so the preview follows the form (as invoices do).
  // biome-ignore lint/correctness/useExhaustiveDependencies: save reads the latest form through a ref
  useEffect(() => {
    if (!dirty || !est.editable || deleted.current) return;
    const t = setTimeout(() => {
      if (!deleted.current) void save();
    }, 800);
    return () => clearTimeout(t);
  }, [form, projectId, dirty, est.editable]);

  async function act(name: string, fn: () => Promise<{ data: unknown }>) {
    if (dirty && est.editable && !(await save())) return;
    setBusy(name);
    setMessage(undefined);
    try {
      const res = await fn();
      if (name === 'convert') {
        const r = res.data as EstimateConvertResult;
        await store(r.estimate);
        await navigate({ to: '/invoices/$invoiceId', params: { invoiceId: r.invoice.id } });
        return;
      }
      await store(res.data as Estimate);
    } catch (err) {
      setMessage(errorMessage(err));
    } finally {
      setBusy(null);
    }
  }

  const amounts: Record<string, string> = {};
  lineKeys.forEach((k, i) => {
    const l = est.lines[i];
    if (l) amounts[k] = formatMoney(l.amount, est.currency);
  });
  const status = est.displayStatus;

  return (
    <div className="grid h-full min-h-0 grid-rows-[48px_minmax(0,1fr)] overflow-hidden lg:grid-cols-[minmax(560px,640px)_minmax(0,1fr)]">
      <header className="flex items-center gap-3 border-b border-line bg-chrome px-4 lg:col-span-2">
        <Link to="/estimates" className="flex items-center gap-1 text-[13px] text-ink-muted hover:text-ink">
          <ChevronLeft className="size-4" /> Estimates
        </Link>
        <h1 className="text-[14px] font-semibold">{est.number}</h1>
        <EstimateStatusBadge status={status} />
        {est.editable && (
          <span role="status" className="text-[12px] text-ink-muted">
            {saving ? 'Saving…' : dirty ? 'Unsaved changes' : 'Saved'}
          </span>
        )}
        <div className="flex-1" />
        <Button
          variant="ghost"
          disabled={busy === 'pdf'}
          onClick={() => {
            setBusy('pdf');
            downloadEstimatePDF(est.id, `${est.number}.pdf`)
              .catch((err) => setMessage(errorMessage(err)))
              .finally(() => setBusy(null));
          }}
        >
          <Download className="size-3.5" /> PDF
        </Button>
        {est.status === 'draft' && !est.sentAt && !est.convertedInvoiceId && (
          <Button variant="ghost" onClick={() => setDeleting(true)} disabled={busy !== null}>
            <Trash2 className="size-3.5" aria-hidden /> Delete draft
          </Button>
        )}
        {est.editable && (
          <Button onClick={() => void save()} disabled={busy !== null || saving}>
            Save
          </Button>
        )}
        <StatusActions est={est} busy={busy} act={act} />
      </header>

      <div className="min-h-0 overflow-y-auto border-r border-line bg-chrome">
        <div className="grid gap-6 px-5 py-5">
          <FormError>{message}</FormError>
          {est.convertedInvoiceId && (
            <p className="rounded-md bg-accent-soft px-3 py-2 text-[13px]">
              Converted to{' '}
              <Link
                to="/invoices/$invoiceId"
                params={{ invoiceId: est.convertedInvoiceId }}
                className="font-medium text-accent hover:underline"
              >
                {est.convertedInvoiceNumber ? `invoice ${est.convertedInvoiceNumber}` : 'an invoice draft'}
              </Link>{' '}
              on {formatDate(est.convertedAt?.slice(0, 10))}.
            </p>
          )}
          {!est.editable && !est.convertedInvoiceId && (
            <p className="text-[13px] text-ink-muted">This estimate is {est.status} and can't be edited.</p>
          )}
          <fieldset disabled={!est.editable} className="m-0 grid min-w-0 gap-6 border-0 p-0">
            <DetailsSection
              form={form}
              set={set}
              errors={errors}
              est={est}
              projectId={projectId}
              setProjectId={(v) => {
                setProjectId(v);
                revision.current += 1;
                setDirty(true);
              }}
            />
            <Section title="Line items">
              <LineItemsEditor
                lines={form.lines}
                onChange={(lines) => set('lines', lines)}
                amounts={amounts}
                errors={errors}
              />
              {errors.lines && <p className="text-[12px] text-danger">{errors.lines}</p>}
            </Section>
            <TaxesSection form={form} set={set} errors={errors} />
            <EstimateTotals est={est} />
            <Section title="Notes">
              <FormField
                label="Notes"
                help="Scope, assumptions and what's not included. Printed under the lines."
                error={errors.notes}
              >
                <TextArea value={form.notes ?? ''} onChange={(e) => set('notes', e.target.value)} rows={3} />
              </FormField>
            </Section>
          </fieldset>
          {est.status !== 'draft' && !est.archivedAt && (
            <div>
              <Button variant="ghost" onClick={() => void act('archive', () => archiveEstimate(est.id))}>
                Archive estimate
              </Button>
            </div>
          )}
        </div>
      </div>

      <div className="hidden min-h-0 overflow-y-auto lg:block">
        <EstimateDesk id={est.id} version={est.updatedAt} />
      </div>
      <DeleteEstimateDialog
        open={deleting}
        est={est}
        onClose={() => setDeleting(false)}
        beforeDelete={async () => {
          deleted.current = true;
          while (inflight.current) await inflight.current;
        }}
        onFailed={() => {
          deleted.current = false;
        }}
      />
    </div>
  );
}

function DeleteEstimateDialog({
  open,
  est,
  onClose,
  beforeDelete,
  onFailed,
}: {
  open: boolean;
  est: Estimate;
  onClose: () => void;
  beforeDelete: () => Promise<void>;
  onFailed: () => void;
}) {
  const qc = useQueryClient();
  const navigate = useNavigate();
  const invalidate = useInvalidateWork();
  const [error, setError] = useState<string>();
  const [busy, setBusy] = useState(false);
  async function remove() {
    setBusy(true);
    setError(undefined);
    try {
      await beforeDelete();
      await deleteEstimate(est.id);
      qc.removeQueries({ queryKey: getGetEstimateQueryKey(est.id) });
      await invalidate();
      await navigate({ to: '/estimates' });
    } catch (err) {
      onFailed();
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
        <p>
          The draft {est.number} for {est.clientName} and its line items will be deleted. This can't be undone, and the
          number won't be reused.
        </p>
        <FormError>{error}</FormError>
      </div>
    </Dialog>
  );
}

function StatusActions({
  est,
  busy,
  act,
}: {
  est: Estimate;
  busy: string | null;
  act: (name: string, fn: () => Promise<{ data: unknown }>) => Promise<void>;
}) {
  if (est.convertedInvoiceId || est.archivedAt) return null;
  const b = (name: string, label: string, fn: () => Promise<{ data: unknown }>, primary = false) => (
    <Button
      key={name}
      variant={primary ? 'primary' : 'secondary'}
      disabled={busy !== null}
      onClick={() => void act(name, fn)}
    >
      {label}
    </Button>
  );
  switch (est.status) {
    case 'draft':
      return b('send', 'Mark as sent', () => sendEstimate(est.id), true);
    case 'sent':
      return (
        <>
          {b('reopen', 'Back to draft', () => reopenEstimate(est.id))}
          {b('decline', 'Mark declined', () => declineEstimate(est.id))}
          {est.displayStatus === 'expired'
            ? b('expire', 'Mark expired', () => expireEstimate(est.id))
            : b('accept', 'Mark accepted', () => acceptEstimate(est.id), true)}
        </>
      );
    case 'accepted':
      return b('convert', 'Convert to invoice', () => convertEstimate(est.id), true);
    case 'declined':
    case 'expired':
      return b('send', 'Send again', () => sendEstimate(est.id));
  }
  return null;
}

function Section({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section className="grid gap-3">
      <h2 className="text-[13px] font-semibold">{title}</h2>
      {children}
    </section>
  );
}

type Setter = <K extends keyof FormState>(k: K, v: FormState[K]) => void;

function DetailsSection({
  form,
  set,
  errors,
  est,
  projectId,
  setProjectId,
}: {
  form: FormState;
  set: Setter;
  errors: Record<string, string>;
  est: Estimate;
  projectId: string;
  setProjectId: (v: string) => void;
}) {
  const currencies = useListCurrencies();
  const templates = useListTemplates();
  const projects = useProjectOptions();
  const currencyList = currencies.data ? unwrap(currencies.data) : [];
  const templateList = templates.data ? unwrap(templates.data) : [];
  const clientProjects = (projects.data ?? []).filter((p) => p.clientId === form.clientId);
  return (
    <Section title="Details">
      <p className="text-[13px] text-ink-muted">
        From {est.businessName} to <strong className="text-ink">{est.clientName}</strong>
      </p>
      <div className="grid grid-cols-2 gap-3">
        <FormField label="Title" error={errors.title}>
          <TextInput value={form.title} placeholder="Estimate" onChange={(e) => set('title', e.target.value)} />
        </FormField>
        <FormField label="Project" error={errors.projectId}>
          <Select value={projectId} onChange={(e) => setProjectId(e.target.value)}>
            <option value="">No project</option>
            {clientProjects.map((p) => (
              <option key={p.id} value={p.id}>
                {p.name}
              </option>
            ))}
          </Select>
        </FormField>
        <FormField label="Estimate date" error={errors.issueDate}>
          <TextInput type="date" value={form.issueDate} onChange={(e) => set('issueDate', e.target.value)} />
        </FormField>
        <FormField label="Valid until" error={errors.validUntil ?? errors.dueDate}>
          <TextInput
            type="date"
            value={form.dueDate}
            min={form.issueDate || undefined}
            onChange={(e) => set('dueDate', e.target.value)}
            aria-invalid={!!(errors.validUntil ?? errors.dueDate)}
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
        <FormField label="Reference" error={errors.reference}>
          <TextInput value={form.reference} onChange={(e) => set('reference', e.target.value)} />
        </FormField>
      </div>
    </Section>
  );
}

function TaxesSection({ form, set, errors }: { form: FormState; set: Setter; errors: Record<string, string> }) {
  return (
    <Section title="Discount and taxes">
      <div className="grid grid-cols-2 gap-3">
        <FormField label="Discount">
          <Select
            value={form.discountKind}
            onChange={(e) => set('discountKind', e.target.value as FormState['discountKind'])}
          >
            <option value="none">No discount</option>
            <option value="percent">Percent off</option>
            <option value="fixed">Amount off</option>
          </Select>
        </FormField>
        {form.discountKind !== 'none' && (
          <FormField
            label={form.discountKind === 'percent' ? 'Percent off' : 'Amount off'}
            error={errors['discount.value']}
          >
            <TextInput
              value={form.discountValue}
              inputMode="decimal"
              className="text-right"
              onChange={(e) => set('discountValue', e.target.value)}
            />
          </FormField>
        )}
      </div>
      {form.taxes.map((t, i) => (
        <div key={t.key} className="grid grid-cols-[minmax(0,1fr)_96px_auto] items-start gap-2">
          <TextInput
            aria-label={`Tax ${i + 1} name`}
            placeholder="GST"
            value={t.name}
            onChange={(e) => set('taxes', patch(form.taxes, t.key, { name: e.target.value }))}
          />
          <TextInput
            aria-label={`Tax ${i + 1} rate, percent`}
            inputMode="decimal"
            className="text-right"
            placeholder="17"
            value={t.rate}
            onChange={(e) => set('taxes', patch(form.taxes, t.key, { rate: e.target.value }))}
          />
          <Button
            variant="ghost"
            size="sm"
            onClick={() =>
              set(
                'taxes',
                form.taxes.filter((x) => x.key !== t.key),
              )
            }
          >
            Remove
          </Button>
          {(errors[`taxes.${t.key}.name`] || errors[`taxes.${t.key}.rate`]) && (
            <p className="col-span-3 text-[12px] text-danger">
              {[errors[`taxes.${t.key}.name`], errors[`taxes.${t.key}.rate`]].filter(Boolean).join('; ')}
            </p>
          )}
        </div>
      ))}
      <div>
        <Button size="sm" onClick={() => set('taxes', [...form.taxes, { key: newKey(), name: '', rate: '' }])}>
          Add tax
        </Button>
      </div>
    </Section>
  );
}

function EstimateTotals({ est }: { est: Estimate }) {
  const m = (v: string) => formatMoney(v, est.currency);
  const rows: [string, string][] = [['Subtotal', m(est.subtotal)]];
  if (est.discount) {
    rows.push([
      est.discount.kind === 'percent' ? `Discount (${est.discount.value}%)` : 'Discount',
      `−${m(est.discountTotal)}`,
    ]);
  }
  for (const t of est.taxes) rows.push([`${t.name} (${t.rate}%)`, m(t.amount)]);
  for (const c of est.charges) rows.push([c.name, m(c.amount)]);
  return (
    <dl
      aria-label="Estimate totals"
      className="ml-auto grid w-full max-w-xs grid-cols-[1fr_auto] gap-x-6 gap-y-1 text-[13px]"
    >
      {rows.map(([k, v]) => (
        <div key={k} className="contents">
          <dt className="text-ink-muted">{k}</dt>
          <dd className="text-right tabular-nums">{v}</dd>
        </div>
      ))}
      <dt className="mt-1 border-t border-line pt-2 font-semibold">Estimate total</dt>
      <dd className="mt-1 border-t border-line pt-2 text-right font-semibold tabular-nums">{m(est.total)}</dd>
    </dl>
  );
}
