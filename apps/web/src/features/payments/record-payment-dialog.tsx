import {
  type PaymentDetail,
  type PaymentInput,
  recordPayment,
  settleFinancePayment,
  useListBusinessProfiles,
  useListCurrencies,
  useListFinanceAccounts,
  useListOpenInvoices,
} from '@invoice-studio/api-client';
import { useMutation } from '@tanstack/react-query';
import { LoaderCircle } from 'lucide-react';
import { type FormEvent, useId, useMemo, useState } from 'react';
import { Button, Select } from '@/components/ui/controls';
import { FormError, FormField, TextArea, TextInput } from '@/components/ui/form';
import { Dialog } from '@/components/ui/page';
import { cleanAmount } from '@/features/finance/model';
import { errorMessage, unwrap } from '@/lib/api';
import { formatDate, formatMoney } from '@/lib/format';
import {
  buildPaymentInput,
  describePreview,
  fieldErrors,
  formProblems,
  newIdempotencyKey,
  type PaymentForm,
  paymentMethods,
  todayISO,
} from './model';
import { useClientOptions, usePaymentPreview, useRefreshAfterPayment } from './queries';

/** The invoice a payment is recorded from, on the invoice page. */
export type PayableInvoice = {
  id: string;
  number?: string;
  clientId: string;
  currency: string;
  /** Server decimal string. */
  balance: string;
  /** Whose receiving account the payment is expected in; the default profile's when unset. */
  businessProfileId?: string;
};

export function RecordPaymentDialog({
  open,
  onClose,
  invoice,
  onRecorded,
}: {
  open: boolean;
  onClose: () => void;
  /** When set, the payment is for this invoice; otherwise the client and invoices are picked. */
  invoice?: PayableInvoice;
  onRecorded?: (p: PaymentDetail) => void;
}) {
  return (
    <Dialog open={open} onClose={onClose} title="Record payment" className="max-w-xl">
      {/* Remount on open so every payment starts from a fresh form and idempotency key. */}
      {open && <RecordPaymentForm invoice={invoice} onClose={onClose} onRecorded={onRecorded} />}
    </Dialog>
  );
}

function initialForm(invoice?: PayableInvoice): PaymentForm {
  return {
    clientId: invoice?.clientId ?? '',
    currency: invoice?.currency ?? 'USD',
    amount: invoice?.balance ?? '',
    receivedOn: todayISO(),
    method: '',
    reference: '',
    notes: '',
    invoiceId: invoice?.id,
    allocations: [],
  };
}

export function RecordPaymentForm({
  invoice,
  onClose,
  onRecorded,
}: {
  invoice?: PayableInvoice;
  onClose: () => void;
  onRecorded?: (p: PaymentDetail) => void;
}) {
  const [form, setForm] = useState<PaymentForm>(() => initialForm(invoice));
  const [idemKey] = useState(newIdempotencyKey);
  const [touched, setTouched] = useState(false);
  const refresh = useRefreshAfterPayment();
  // One key per dialog: a retried submit (double click, flaky network) can't record twice.
  const record = useMutation({
    mutationFn: async (data: PaymentInput) =>
      unwrap(await recordPayment(data, { headers: { 'Idempotency-Key': idemKey } })) as PaymentDetail,
  });
  const methodsId = useId();
  const destination = useDestination(invoice?.businessProfileId);
  const [arrived, setArrived] = useState('');
  // Set when the payment is saved but could not be added to the account.
  const [notLanded, setNotLanded] = useState<string | null>(null);

  const set = <K extends keyof PaymentForm>(k: K, v: PaymentForm[K]) => setForm((f) => ({ ...f, [k]: v }));

  const problems = formProblems(form);
  const ready = Object.keys(problems).length === 0;
  const input = useMemo(() => (ready ? buildPaymentInput(form) : null), [ready, form]);
  const preview = usePaymentPreview(input);
  const submitError = fieldErrors(record.error);
  const previewError = preview.isError && !preview.isFetching ? fieldErrors(preview.error) : null;
  const errors = { ...previewError?.fields, ...submitError.fields };
  // Problems with fields the form shows inline stay there; anything else (an
  // invoice, an allocation) is explained in the preview area.
  const inline = ['clientId', 'currency', 'amount', 'receivedOn'];
  const account = destination.account;
  const converted = !!account && account.currency !== form.currency;
  const arrivedMissing = converted && arrived.trim() === '';
  const previewMessage =
    previewError && !Object.keys(previewError.fields).some((k) => inline.includes(k)) ? previewError.message : null;

  async function submit(e: FormEvent) {
    e.preventDefault();
    setTouched(true);
    if (!input || arrivedMissing) return;
    let res: PaymentDetail;
    try {
      res = await record.mutateAsync(input);
    } catch {
      return; // Shown from record.error.
    }
    if (account) {
      try {
        // No idempotency key: the server never records more than the payment.
        await settleFinancePayment(res.id, {
          accountId: account.id,
          amountCredited: cleanAmount(converted ? arrived : form.amount),
          settledOn: form.receivedOn,
        });
      } catch (err) {
        await refresh();
        setNotLanded(
          `The payment is saved, but it isn't in ${account.name} yet: ${errorMessage(err)} Add it from the payment's page.`,
        );
        return;
      }
    }
    await refresh();
    onRecorded?.(res);
    onClose();
  }

  const show = (k: 'clientId' | 'amount' | 'receivedOn') => (touched ? problems[k] : undefined) ?? errors[k];

  return (
    <form onSubmit={submit} className="grid gap-4" noValidate>
      {!invoice && (
        <PayerFields form={form} setForm={setForm} clientError={show('clientId')} currencyError={errors.currency} />
      )}

      <div className="grid grid-cols-2 gap-3">
        <FormField
          label={`Amount received (${form.currency})`}
          error={show('amount')}
          help={invoice ? `Balance due is ${formatMoney(invoice.balance, invoice.currency)}.` : undefined}
        >
          <TextInput
            inputMode="decimal"
            autoComplete="off"
            value={form.amount}
            onChange={(e) => set('amount', e.target.value)}
            aria-invalid={!!show('amount')}
            className="text-right tabular-nums"
            autoFocus={!!invoice}
          />
        </FormField>
        <FormField label="Received on" error={show('receivedOn')}>
          <TextInput
            type="date"
            value={form.receivedOn}
            onChange={(e) => set('receivedOn', e.target.value)}
            aria-invalid={!!show('receivedOn')}
          />
        </FormField>
        <FormField label="Method" help="How the money arrived">
          <TextInput
            list={methodsId}
            value={form.method}
            onChange={(e) => set('method', e.target.value)}
            maxLength={100}
            placeholder="Bank transfer"
          />
          <datalist id={methodsId}>
            {paymentMethods.map((m) => (
              <option key={m} value={m} />
            ))}
          </datalist>
        </FormField>
        <FormField label="Reference" help="Transaction ID or note from the bank">
          <TextInput value={form.reference} onChange={(e) => set('reference', e.target.value)} maxLength={200} />
        </FormField>
      </div>

      {destination.accounts.length > 0 && (
        <div className="grid grid-cols-2 gap-3">
          <FormField label="Paid into" help="Change it if the client paid somewhere else">
            <Select value={account?.id ?? ''} onChange={(e) => destination.choose(e.target.value)}>
              <option value="">Don't add to an account</option>
              {destination.accounts.map((a) => (
                <option key={a.id} value={a.id}>
                  {a.name} ({a.currency})
                </option>
              ))}
            </Select>
          </FormField>
          {converted && (
            <FormField
              label={`Amount that arrived (${account.currency})`}
              help="What the account actually received"
              error={touched && arrivedMissing ? 'Enter the amount that arrived.' : undefined}
            >
              <TextInput
                inputMode="decimal"
                autoComplete="off"
                className="text-right tabular-nums"
                value={arrived}
                onChange={(e) => setArrived(e.target.value)}
              />
            </FormField>
          )}
        </div>
      )}

      <FormField label="Notes" help="Private, never printed">
        <TextArea rows={2} value={form.notes} onChange={(e) => set('notes', e.target.value)} maxLength={2000} />
      </FormField>

      <PreviewPanel
        invoice={invoice}
        preview={preview.data && input ? preview.data : undefined}
        error={previewMessage}
        loading={preview.isFetching}
        hasInput={input !== null}
      />

      <FormError>{notLanded ?? submitError.message}</FormError>

      <div className="-mx-5 -mb-4 flex justify-end gap-2 border-t border-line px-5 py-3">
        <Button onClick={onClose}>{notLanded ? 'Close' : 'Cancel'}</Button>
        <Button type="submit" variant="primary" disabled={record.isPending || !!notLanded}>
          {record.isPending && <LoaderCircle className="size-3.5 animate-spin" aria-hidden />}
          Record payment
        </Button>
      </div>
    </form>
  );
}

/**
 * The open accounts, and the one a payment goes into: the business profile's
 * receiving account until another is picked.
 */
function useDestination(businessProfileId?: string) {
  const accountsQuery = useListFinanceAccounts({ limit: 200 });
  const profilesQuery = useListBusinessProfiles();
  const [picked, setPicked] = useState<string | null>(null);
  const accounts = (accountsQuery.data ? unwrap(accountsQuery.data).items : undefined) ?? [];
  const profiles = profilesQuery.data ? unwrap(profilesQuery.data) : [];
  const profile = Array.isArray(profiles)
    ? profiles.find((p) => (businessProfileId ? p.id === businessProfileId : p.isDefault))
    : undefined;
  const id = picked ?? profile?.receivingAccountId ?? '';
  return { accounts, account: accounts.find((a) => a.id === id), choose: setPicked };
}

/** Client, currency and (optionally) invoices to apply the payment to. */
function PayerFields({
  form,
  setForm,
  clientError,
  currencyError,
}: {
  form: PaymentForm;
  setForm: (fn: (f: PaymentForm) => PaymentForm) => void;
  clientError?: string;
  currencyError?: string;
}) {
  const clients = useClientOptions();
  const currencies = useListCurrencies();
  const open = useListOpenInvoices(
    { clientId: form.clientId, currency: form.currency },
    { query: { enabled: !!form.clientId } },
  );
  const invoices = open.data ? unwrap(open.data) : [];
  const allInvoices = useListOpenInvoices();
  // Clients with open invoices are listed even if the clients list can't be read.
  const options = useMemo(() => {
    const byId = new Map((clients.data ?? []).map((c) => [c.id, c.name]));
    for (const inv of allInvoices.data ? unwrap(allInvoices.data) : []) {
      if (!byId.has(inv.clientId)) byId.set(inv.clientId, inv.clientName);
    }
    return [...byId].map(([id, name]) => ({ id, name })).sort((a, b) => a.name.localeCompare(b.name));
  }, [clients.data, allInvoices.data]);

  const amountFor = (id: string) => form.allocations.find((a) => a.invoiceId === id)?.amount ?? '';
  const setAmountFor = (id: string, amount: string) =>
    setForm((f) => {
      const rest = f.allocations.filter((a) => a.invoiceId !== id);
      return { ...f, allocations: amount === '' ? rest : [...rest, { invoiceId: id, amount }] };
    });

  return (
    <>
      <div className="grid grid-cols-[1fr_8rem] gap-3">
        <FormField label="Client" error={clientError}>
          <Select
            value={form.clientId}
            onChange={(e) => setForm((f) => ({ ...f, clientId: e.target.value, allocations: [] }))}
            aria-invalid={!!clientError}
          >
            <option value="">Choose a client…</option>
            {options.map((c) => (
              <option key={c.id} value={c.id}>
                {c.name}
              </option>
            ))}
          </Select>
        </FormField>
        <FormField label="Currency" error={currencyError}>
          <Select
            value={form.currency}
            onChange={(e) => setForm((f) => ({ ...f, currency: e.target.value, allocations: [] }))}
          >
            {(currencies.data ? unwrap(currencies.data) : [{ code: form.currency }]).map((c) => (
              <option key={c.code} value={c.code}>
                {c.code}
              </option>
            ))}
          </Select>
        </FormField>
      </div>

      {form.clientId && (
        <fieldset className="m-0 grid gap-2 border-0 p-0">
          <legend className="mb-1.5 text-[12px] font-medium">Apply to invoices</legend>
          {open.isPending ? (
            <p className="text-[13px] text-ink-muted">Loading open invoices…</p>
          ) : invoices.length === 0 ? (
            <p className="text-[13px] text-ink-muted">
              No open {form.currency} invoices for this client. The whole payment becomes client credit, which you can
              apply to a later invoice.
            </p>
          ) : (
            <ul className="m-0 grid list-none divide-y divide-line rounded-md border border-line p-0">
              {invoices.map((inv) => (
                <li key={inv.id} className="grid grid-cols-[1fr_auto_7.5rem] items-center gap-3 px-3 py-2">
                  <span className="min-w-0">
                    <span className="font-medium">{inv.number}</span>
                    <span className="ml-2 text-[12px] text-ink-muted">
                      {inv.dueDate ? `Due ${formatDate(inv.dueDate)}` : ''}
                    </span>
                  </span>
                  <button
                    type="button"
                    className="text-right text-[12px] text-ink-muted tabular-nums hover:text-accent"
                    title="Apply the full balance"
                    onClick={() => setAmountFor(inv.id, inv.balance)}
                  >
                    {formatMoney(inv.balance, inv.currency)} due
                  </button>
                  <TextInput
                    aria-label={`Amount for ${inv.number}`}
                    inputMode="decimal"
                    placeholder="0.00"
                    className="text-right tabular-nums"
                    value={amountFor(inv.id)}
                    onChange={(e) => setAmountFor(inv.id, e.target.value)}
                  />
                </li>
              ))}
            </ul>
          )}
        </fieldset>
      )}
    </>
  );
}

/** What the server says the payment will do. */
function PreviewPanel({
  invoice,
  preview,
  error,
  loading,
  hasInput,
}: {
  invoice?: PayableInvoice;
  preview?: PaymentDetail;
  error: string | null;
  loading: boolean;
  hasInput: boolean;
}) {
  if (error) {
    return (
      <p role="alert" className="text-[13px] text-danger">
        {error}
      </p>
    );
  }
  if (!hasInput || !preview) {
    return (
      <p className="text-[13px] text-ink-muted">
        {invoice
          ? 'If the client paid more than the balance, the rest becomes client credit for a later invoice.'
          : 'Anything not applied to an invoice becomes client credit.'}
      </p>
    );
  }
  const p = describePreview(preview);
  return (
    <div
      aria-live="polite"
      className="grid gap-1 rounded-md border-l-2 border-accent bg-accent-soft/50 px-3 py-2 text-[13px]"
      data-loading={loading || undefined}
    >
      {p.applied.length === 0 ? (
        <span>Nothing is applied to an invoice.</span>
      ) : (
        p.applied.map((a) => (
          <span key={a.invoice}>
            <span className="tabular-nums">{a.amount}</span> applied to {invoice ? 'this invoice' : a.invoice}
          </span>
        ))
      )}
      {p.credit && <span className="font-medium">{p.credit}</span>}
    </div>
  );
}
