import {
  createFinanceAccount,
  type FinanceAccount,
  type FinanceAccountInput,
  updateFinanceAccount,
  useListCurrencies,
} from '@invoice-studio/api-client';
import { useMutation } from '@tanstack/react-query';
import { LoaderCircle } from 'lucide-react';
import { type FormEvent, useState } from 'react';
import { Button, Select } from '@/components/ui/controls';
import { FormError, FormField, TextArea, TextInput } from '@/components/ui/form';
import { Dialog } from '@/components/ui/page';
import type { PaymentRow } from '@/features/business/form-model';
import { newRow } from '@/features/business/form-model';
import { PaymentDetailsEditor } from '@/features/business/payment-details-editor';
import { fieldErrors, todayISO } from '@/features/payments/model';
import { unwrap } from '@/lib/api';
import { type AccountKind, accountKinds, cleanAmount } from './model';
import { useRefreshFinance } from './queries';

/** Adds an account, or edits one when `account` is given. */
export function AccountDialog({
  open,
  onClose,
  account,
  defaultCurrency,
  onSaved,
}: {
  open: boolean;
  onClose: () => void;
  account?: FinanceAccount;
  defaultCurrency?: string;
  onSaved?: (a: FinanceAccount) => void;
}) {
  return (
    <Dialog open={open} onClose={onClose} title={account ? 'Edit account' : 'Add account'}>
      {open && <AccountForm account={account} defaultCurrency={defaultCurrency} onClose={onClose} onSaved={onSaved} />}
    </Dialog>
  );
}

function AccountForm({
  account,
  defaultCurrency,
  onClose,
  onSaved,
}: {
  account?: FinanceAccount;
  defaultCurrency?: string;
  onClose: () => void;
  onSaved?: (a: FinanceAccount) => void;
}) {
  const [form, setForm] = useState<FinanceAccountInput>(() => ({
    name: account?.name ?? '',
    kind: (account?.kind ?? 'bank') as AccountKind,
    currency: account?.currency ?? defaultCurrency ?? 'USD',
    institution: account?.institution ?? '',
    openingBalance: account?.openingBalance ?? '0',
    openingDate: account?.openingDate ?? todayISO(),
    notes: account?.notes ?? '',
  }));
  const [rows, setRows] = useState<PaymentRow[]>(() =>
    (account?.paymentDetails ?? []).map((l) => newRow(l.label, l.value)),
  );
  // Completely empty rows are dropped; `sent[i]` is the row the server calls paymentDetails[i].
  const sent = rows.filter((r) => r.label.trim() !== '' || r.value.trim() !== '');
  const currencies = useListCurrencies();
  const refresh = useRefreshFinance();
  const save = useMutation({
    mutationFn: async (body: FinanceAccountInput) =>
      unwrap(
        account ? await updateFinanceAccount(account.id, body) : await createFinanceAccount(body),
      ) as FinanceAccount,
  });
  const errs = fieldErrors(save.error);
  const set = <K extends keyof FinanceAccountInput>(k: K, v: FinanceAccountInput[K]) =>
    setForm((f) => ({ ...f, [k]: v }));
  const currencyLocked = !!account && account.transactionCount > 0;

  async function submit(e: FormEvent) {
    e.preventDefault();
    e.stopPropagation();
    try {
      const a = await save.mutateAsync({
        ...form,
        openingBalance: cleanAmount(form.openingBalance ?? '') || '0',
        paymentDetails: sent.map((r) => ({ label: r.label, value: r.value })),
      });
      await refresh();
      onSaved?.(a);
      onClose();
    } catch {
      // shown below
    }
  }

  return (
    <form onSubmit={submit} className="grid gap-4" noValidate>
      <FormField label="Name" error={errs.fields.name}>
        <TextInput
          value={form.name}
          onChange={(e) => set('name', e.target.value)}
          maxLength={120}
          placeholder="Business current account"
          aria-invalid={!!errs.fields.name}
          autoFocus
        />
      </FormField>
      <div className="grid grid-cols-2 gap-3">
        <FormField label="Type" error={errs.fields.kind}>
          <Select value={form.kind} onChange={(e) => set('kind', e.target.value as AccountKind)}>
            {accountKinds.map((k) => (
              <option key={k.value} value={k.value}>
                {k.label}
              </option>
            ))}
          </Select>
        </FormField>
        <FormField
          label="Currency"
          error={errs.fields.currency}
          help={currencyLocked ? 'Fixed once the account has transactions' : undefined}
        >
          <Select value={form.currency} onChange={(e) => set('currency', e.target.value)} disabled={currencyLocked}>
            {(currencies.data ? unwrap(currencies.data) : [{ code: form.currency, name: form.currency }]).map((c) => (
              <option key={c.code} value={c.code}>
                {c.code} — {c.name}
              </option>
            ))}
          </Select>
        </FormField>
        <FormField label={`Opening balance (${form.currency})`} error={errs.fields.openingBalance}>
          <TextInput
            inputMode="decimal"
            className="text-right tabular-nums"
            value={form.openingBalance}
            onChange={(e) => set('openingBalance', e.target.value)}
            aria-invalid={!!errs.fields.openingBalance}
          />
        </FormField>
        <FormField label="Opening date" error={errs.fields.openingDate} help="Transactions start from this date">
          <TextInput type="date" value={form.openingDate} onChange={(e) => set('openingDate', e.target.value)} />
        </FormField>
      </div>
      <FormField label="Bank or provider" help="Optional, for your reference">
        <TextInput value={form.institution} onChange={(e) => set('institution', e.target.value)} maxLength={120} />
      </FormField>
      <fieldset className="m-0 grid gap-2 border-0 p-0">
        <legend className="mb-1.5 text-[12px] font-medium">Details for getting paid</legend>
        <p className="text-[12px] text-ink-muted">
          Account number, IBAN and so on. Invoices print these when a business profile is paid into this account.
        </p>
        <PaymentDetailsEditor rows={rows} onChange={setRows} errors={rowErrors(errs.fields, sent)} />
      </fieldset>
      <FormField label="Notes" help="Private">
        <TextArea rows={2} value={form.notes} onChange={(e) => set('notes', e.target.value)} maxLength={2000} />
      </FormField>
      <FormError>
        {Object.keys(errs.fields).every((k) => k.startsWith('paymentDetails')) ? errs.message : null}
      </FormError>
      <div className="-mx-5 -mb-4 flex justify-end gap-2 border-t border-line px-5 py-3">
        <Button onClick={onClose}>Cancel</Button>
        <Button type="submit" variant="primary" disabled={save.isPending}>
          {save.isPending && <LoaderCircle className="size-3.5 animate-spin" aria-hidden />}
          {account ? 'Save account' : 'Add account'}
        </Button>
      </div>
    </form>
  );
}

/** Server errors for `paymentDetails[2]` shown on the row that was sent third. */
function rowErrors(fields: Record<string, string>, sent: PaymentRow[]) {
  const out: Record<string, string> = {};
  for (const [field, message] of Object.entries(fields)) {
    const m = /^paymentDetails\[(\d+)\]/.exec(field);
    const row = m && sent[Number(m[1])];
    if (row) out[`paymentDetails.${row.key}.label`] = message;
  }
  return out;
}
