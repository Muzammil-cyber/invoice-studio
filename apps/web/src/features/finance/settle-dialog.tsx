import {
  type FinanceSettlement,
  type FinanceSettlementInput,
  settleFinancePayment,
  useListFinanceUnsettledPayments,
} from '@invoice-studio/api-client';
import { keepPreviousData, useMutation, useQuery } from '@tanstack/react-query';
import { type FormEvent, useMemo, useState } from 'react';
import { Button, Select } from '@/components/ui/controls';
import { FormError, FormField, TextInput } from '@/components/ui/form';
import { Dialog } from '@/components/ui/page';
import { fieldErrors, newIdempotencyKey, todayISO } from '@/features/payments/model';
import { unwrap } from '@/lib/api';
import { formatDate, formatMoney } from '@/lib/format';
import { useDebounced } from '@/lib/use-debounced';
import { cleanAmount, isNegative, isZeroAmount } from './model';
import { useAccountOptions } from './money-dialogs';
import { useRefreshFinance } from './queries';

/**
 * Records where a client payment landed: pick the payment (or pass one) and the
 * account, enter what arrived and the fee. The server works out the actual
 * rate and the FX difference.
 */
export function SettleDialog({
  open,
  onClose,
  accountId,
  paymentId,
}: {
  open: boolean;
  onClose: () => void;
  accountId?: string;
  paymentId?: string;
}) {
  return (
    <Dialog open={open} onClose={onClose} title="Record where a payment landed" className="max-w-xl">
      {open && <SettleForm accountId={accountId} paymentId={paymentId} onClose={onClose} />}
    </Dialog>
  );
}

function SettleForm({
  accountId,
  paymentId,
  onClose,
}: {
  accountId?: string;
  paymentId?: string;
  onClose: () => void;
}) {
  const accounts = useAccountOptions();
  const unsettled = useListFinanceUnsettledPayments();
  const payments = unsettled.data ? unwrap(unsettled.data) : [];
  const [form, setForm] = useState({
    paymentId: paymentId ?? '',
    accountId: accountId ?? '',
    settledOn: todayISO(),
    amountCredited: '',
    fee: '',
    paymentAmount: '',
    marketRate: '',
  });
  const [key] = useState(newIdempotencyKey);
  const refresh = useRefreshFinance();
  const set = (k: keyof typeof form, v: string) => setForm((f) => ({ ...f, [k]: v }));
  const payment = payments.find((p) => p.paymentId === form.paymentId);
  const account = accounts.find((a) => a.id === form.accountId);
  const crossCurrency = !!payment && !!account && payment.currency !== account.currency;

  const input: FinanceSettlementInput | null = useMemo(() => {
    if (!form.paymentId || !form.accountId || !cleanAmount(form.amountCredited)) return null;
    return {
      accountId: form.accountId,
      settledOn: form.settledOn,
      amountCredited: cleanAmount(form.amountCredited),
      fee: cleanAmount(form.fee),
      paymentAmount: cleanAmount(form.paymentAmount) || undefined,
      marketRate: crossCurrency ? cleanAmount(form.marketRate) || undefined : undefined,
    };
  }, [form, crossCurrency]);
  const debounced = useDebounced(input, 300);
  const preview = useQuery<FinanceSettlement>({
    queryKey: ['finance-preview', 'settlement', form.paymentId, debounced],
    enabled: debounced !== null,
    retry: false,
    placeholderData: keepPreviousData,
    queryFn: async ({ signal }) => {
      if (!debounced) throw new Error('nothing to preview');
      return unwrap(
        await settleFinancePayment(form.paymentId, { ...debounced, dryRun: true }, { signal }),
      ) as FinanceSettlement;
    },
  });
  const save = useMutation({
    mutationFn: async (body: FinanceSettlementInput) =>
      unwrap(
        await settleFinancePayment(form.paymentId, body, { headers: { 'Idempotency-Key': key } }),
      ) as FinanceSettlement,
  });
  const errs = fieldErrors(save.error ?? (preview.isError && !preview.isFetching ? preview.error : null));
  const needsRate = !!errs.fields.marketRate;

  async function submit(e: FormEvent) {
    e.preventDefault();
    if (!input) return;
    try {
      await save.mutateAsync(input);
      await refresh();
      onClose();
    } catch {
      // shown below
    }
  }

  const p = input && preview.data && !preview.isError ? preview.data : undefined;
  const shown = ['accountId', 'settledOn', 'amountCredited', 'fee', 'paymentAmount', 'marketRate'];
  return (
    <form onSubmit={submit} className="grid gap-4" noValidate>
      <FormField label="Payment" error={errs.fields.paymentId}>
        <Select
          value={form.paymentId}
          onChange={(e) => set('paymentId', e.target.value)}
          disabled={!!paymentId && !!payment}
        >
          <option value="">Choose a payment…</option>
          {payments.map((pm) => (
            <option key={pm.paymentId} value={pm.paymentId}>
              {pm.clientName} · {formatMoney(pm.unsettled, pm.currency)} · {formatDate(pm.receivedOn)}
            </option>
          ))}
        </Select>
      </FormField>
      <div className="grid grid-cols-2 gap-3">
        <FormField label="Landed in" error={errs.fields.accountId}>
          <Select
            value={form.accountId}
            onChange={(e) => set('accountId', e.target.value)}
            aria-invalid={!!errs.fields.accountId}
          >
            <option value="">Choose an account…</option>
            {accounts.map((a) => (
              <option key={a.id} value={a.id}>
                {a.name} ({a.currency})
              </option>
            ))}
          </Select>
        </FormField>
        <FormField label="Arrived on" error={errs.fields.settledOn}>
          <TextInput type="date" value={form.settledOn} onChange={(e) => set('settledOn', e.target.value)} />
        </FormField>
        <FormField
          label={`Amount credited${account ? ` (${account.currency})` : ''}`}
          error={errs.fields.amountCredited}
          help="What the account actually gained"
        >
          <TextInput
            inputMode="decimal"
            className="text-right tabular-nums"
            value={form.amountCredited}
            onChange={(e) => set('amountCredited', e.target.value)}
          />
        </FormField>
        <FormField
          label={`Fee${account ? ` (${account.currency})` : ''}`}
          error={errs.fields.fee}
          help="Kept by the bank or provider"
        >
          <TextInput
            inputMode="decimal"
            className="text-right tabular-nums"
            value={form.fee}
            onChange={(e) => set('fee', e.target.value)}
          />
        </FormField>
        <FormField
          label={`Part of the payment${payment ? ` (${payment.currency})` : ''}`}
          error={errs.fields.paymentAmount}
          help={
            payment
              ? `Leave empty for all ${formatMoney(payment.unsettled, payment.currency)}`
              : 'Leave empty for all of it'
          }
        >
          <TextInput
            inputMode="decimal"
            className="text-right tabular-nums"
            value={form.paymentAmount}
            onChange={(e) => set('paymentAmount', e.target.value)}
          />
        </FormField>
        {crossCurrency && (
          <FormField
            label={`Market rate (1 ${payment?.currency} = ? ${account?.currency})`}
            error={errs.fields.marketRate}
            help={needsRate ? undefined : `On ${formatDate(payment?.receivedOn)}. Leave empty to use the stored rate.`}
          >
            <TextInput
              inputMode="decimal"
              className="text-right tabular-nums"
              value={form.marketRate}
              onChange={(e) => set('marketRate', e.target.value)}
              aria-invalid={needsRate}
            />
          </FormField>
        )}
      </div>
      {p && (
        <output
          aria-live="polite"
          aria-label="Settlement figures"
          className="grid gap-1 rounded-md bg-ink/4 px-3 py-2 text-[13px]"
        >
          <span>
            {formatMoney(p.paymentAmount, p.paymentCurrency)} landed as {formatMoney(p.grossAmount, p.settledCurrency)}
            {!isZeroAmount(p.fee) &&
              ` (${formatMoney(p.amountCredited, p.settledCurrency)} credited + ${formatMoney(p.fee, p.settledCurrency)} fee)`}
            .
          </span>
          {p.paymentCurrency !== p.settledCurrency && (
            <>
              <span className="text-ink-muted">
                Actual rate {p.actualRate}; market rate {p.marketRate} on {formatDate(p.marketRateDate)} (
                {p.marketRateSource}) would give {formatMoney(p.expectedAmount, p.settledCurrency)}.
              </span>
              <span className={isNegative(p.fxDifference) ? 'text-danger' : 'text-accent'}>
                {isZeroAmount(p.fxDifference)
                  ? 'No FX difference.'
                  : isNegative(p.fxDifference)
                    ? `FX loss of ${formatMoney(p.fxDifference.replace(/^-/, ''), p.settledCurrency)}.`
                    : `FX gain of ${formatMoney(p.fxDifference, p.settledCurrency)}.`}
              </span>
            </>
          )}
        </output>
      )}
      <FormError>{generalMessage(errs, shown)}</FormError>
      <div className="-mx-5 -mb-4 flex justify-end gap-2 border-t border-line px-5 py-3">
        <Button onClick={onClose}>Cancel</Button>
        <Button type="submit" variant="primary" disabled={save.isPending || !input}>
          Record deposit
        </Button>
      </div>
    </form>
  );
}

function generalMessage(errs: { fields: Record<string, string>; message: string | null }, shown: string[]) {
  return Object.keys(errs.fields).some((k) => shown.includes(k)) ? null : errs.message;
}
