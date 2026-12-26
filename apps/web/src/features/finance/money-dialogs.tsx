import {
  type FinanceAccount,
  type FinanceConversion,
  type FinanceConversionInput,
  type FinanceTransaction,
  type FinanceTransactionInput,
  type FinanceTransfer,
  type FinanceTransferInput,
  recordFinanceConversion,
  recordFinanceTransaction,
  recordFinanceTransfer,
  useListFinanceAccounts,
} from '@invoice-studio/api-client';
import { keepPreviousData, useMutation, useQuery } from '@tanstack/react-query';
import { LoaderCircle } from 'lucide-react';
import { type FormEvent, type ReactNode, useMemo, useState } from 'react';
import { Button, Segmented, Select } from '@/components/ui/controls';
import { FormError, FormField, TextInput } from '@/components/ui/form';
import { Dialog } from '@/components/ui/page';
import { fieldErrors, newIdempotencyKey, todayISO } from '@/features/payments/model';
import { unwrap } from '@/lib/api';
import { formatMoney } from '@/lib/format';
import { useDebounced } from '@/lib/use-debounced';
import { cleanAmount, directionFor, isZeroAmount, type ManualKind, signedAmount } from './model';
import { useRefreshFinance } from './queries';

/** Open accounts to pick from. */
export function useAccountOptions() {
  const q = useListFinanceAccounts({ limit: 200 });
  return q.data ? unwrap(q.data).items : [];
}

function AccountSelect({
  label,
  value,
  onChange,
  accounts,
  error,
  exclude,
}: {
  label: string;
  value: string;
  onChange: (id: string) => void;
  accounts: FinanceAccount[];
  error?: string;
  exclude?: string;
}) {
  return (
    <FormField label={label} error={error}>
      <Select value={value} onChange={(e) => onChange(e.target.value)} aria-invalid={!!error}>
        <option value="">Choose an account…</option>
        {accounts
          .filter((a) => a.id !== exclude)
          .map((a) => (
            <option key={a.id} value={a.id}>
              {a.name} ({a.currency})
            </option>
          ))}
      </Select>
    </FormField>
  );
}

function Footer({ onClose, pending, label }: { onClose: () => void; pending: boolean; label: string }) {
  return (
    <div className="-mx-5 -mb-4 flex justify-end gap-2 border-t border-line px-5 py-3">
      <Button onClick={onClose}>Cancel</Button>
      <Button type="submit" variant="primary" disabled={pending}>
        {pending && <LoaderCircle className="size-3.5 animate-spin" aria-hidden />}
        {label}
      </Button>
    </div>
  );
}

function generalError(
  errs: { fields: Record<string, string>; message: string | null },
  shown: string[],
): string | null {
  return Object.keys(errs.fields).some((k) => shown.includes(k)) ? null : errs.message;
}

// ── Transactions ───────────────────────────────────────────────────────────

const kindOptions: { value: ManualKind; label: string }[] = [
  { value: 'deposit', label: 'Money in' },
  { value: 'withdrawal', label: 'Money out' },
  { value: 'fee', label: 'Fee' },
  { value: 'adjustment', label: 'Adjustment' },
];

export function TransactionDialog({
  open,
  onClose,
  account,
}: {
  open: boolean;
  onClose: () => void;
  account: FinanceAccount;
}) {
  return (
    <Dialog open={open} onClose={onClose} title="Add transaction">
      {open && <TransactionForm account={account} onClose={onClose} />}
    </Dialog>
  );
}

function TransactionForm({ account, onClose }: { account: FinanceAccount; onClose: () => void }) {
  const [kind, setKind] = useState<ManualKind>('deposit');
  const [adjustDir, setAdjustDir] = useState<'in' | 'out'>('in');
  const [amount, setAmount] = useState('');
  const [on, setOn] = useState(todayISO());
  const [description, setDescription] = useState('');
  const [counterparty, setCounterparty] = useState('');
  const [category, setCategory] = useState('');
  const [key] = useState(newIdempotencyKey);
  const refresh = useRefreshFinance();
  const save = useMutation({
    mutationFn: async (body: FinanceTransactionInput) =>
      unwrap(await recordFinanceTransaction(body, { headers: { 'Idempotency-Key': key } })) as FinanceTransaction,
  });
  const errs = fieldErrors(save.error);
  const dir = directionFor(kind) ?? adjustDir;

  async function submit(e: FormEvent) {
    e.preventDefault();
    try {
      await save.mutateAsync({
        accountId: account.id,
        kind,
        amount: signedAmount(dir, amount),
        occurredOn: on,
        description,
        counterparty,
        category,
      });
      await refresh();
      onClose();
    } catch {
      // shown below
    }
  }

  return (
    <form onSubmit={submit} className="grid gap-4" noValidate>
      <Segmented label="Kind" value={kind} options={kindOptions} onChange={setKind} />
      {kind === 'adjustment' && (
        <Segmented
          label="Direction"
          value={adjustDir}
          options={[
            { value: 'in', label: 'Increase balance' },
            { value: 'out', label: 'Decrease balance' },
          ]}
          onChange={setAdjustDir}
        />
      )}
      <div className="grid grid-cols-2 gap-3">
        <FormField label={`Amount (${account.currency})`} error={errs.fields.amount}>
          <TextInput
            inputMode="decimal"
            className="text-right tabular-nums"
            value={amount}
            onChange={(e) => setAmount(e.target.value)}
            aria-invalid={!!errs.fields.amount}
            autoFocus
          />
        </FormField>
        <FormField label="Date" error={errs.fields.occurredOn}>
          <TextInput type="date" value={on} onChange={(e) => setOn(e.target.value)} />
        </FormField>
        <FormField label="Description">
          <TextInput value={description} onChange={(e) => setDescription(e.target.value)} maxLength={500} />
        </FormField>
        <FormField label={dir === 'in' ? 'From' : 'To'} help="Who paid or was paid">
          <TextInput value={counterparty} onChange={(e) => setCounterparty(e.target.value)} maxLength={200} />
        </FormField>
        <FormField label="Category" help="Optional, e.g. Software">
          <TextInput value={category} onChange={(e) => setCategory(e.target.value)} maxLength={100} />
        </FormField>
      </div>
      <FormError>{generalError(errs, ['amount', 'occurredOn'])}</FormError>
      <Footer onClose={onClose} pending={save.isPending} label="Add transaction" />
    </form>
  );
}

// ── Transfers ──────────────────────────────────────────────────────────────

export function TransferDialog({ open, onClose, from }: { open: boolean; onClose: () => void; from?: string }) {
  return (
    <Dialog open={open} onClose={onClose} title="Transfer between accounts">
      {open && <TransferForm from={from} onClose={onClose} />}
    </Dialog>
  );
}

function TransferForm({ from, onClose }: { from?: string; onClose: () => void }) {
  const accounts = useAccountOptions();
  const [form, setForm] = useState({
    fromAccountId: from ?? '',
    toAccountId: '',
    amountOut: '',
    amountIn: '',
    fee: '',
    occurredOn: todayISO(),
    description: '',
  });
  const [key] = useState(newIdempotencyKey);
  const refresh = useRefreshFinance();
  const save = useMutation({
    mutationFn: async (body: FinanceTransferInput) =>
      unwrap(await recordFinanceTransfer(body, { headers: { 'Idempotency-Key': key } })) as FinanceTransfer,
  });
  const errs = fieldErrors(save.error);
  const set = (k: keyof typeof form, v: string) => setForm((f) => ({ ...f, [k]: v }));
  const src = accounts.find((a) => a.id === form.fromAccountId);
  const dst = accounts.find((a) => a.id === form.toAccountId);
  const crossCurrency = !!src && !!dst && src.currency !== dst.currency;

  async function submit(e: FormEvent) {
    e.preventDefault();
    try {
      await save.mutateAsync({
        ...form,
        amountOut: cleanAmount(form.amountOut),
        amountIn: crossCurrency ? cleanAmount(form.amountIn) : undefined,
        fee: cleanAmount(form.fee),
      });
      await refresh();
      onClose();
    } catch {
      // shown below
    }
  }

  return (
    <form onSubmit={submit} className="grid gap-4" noValidate>
      <div className="grid grid-cols-2 gap-3">
        <AccountSelect
          label="From"
          value={form.fromAccountId}
          onChange={(v) => set('fromAccountId', v)}
          accounts={accounts}
          error={errs.fields.fromAccountId}
        />
        <AccountSelect
          label="To"
          value={form.toAccountId}
          onChange={(v) => set('toAccountId', v)}
          accounts={accounts}
          exclude={form.fromAccountId}
          error={errs.fields.toAccountId}
        />
        <FormField label={`Amount sent${src ? ` (${src.currency})` : ''}`} error={errs.fields.amountOut}>
          <TextInput
            inputMode="decimal"
            className="text-right tabular-nums"
            value={form.amountOut}
            onChange={(e) => set('amountOut', e.target.value)}
          />
        </FormField>
        {crossCurrency ? (
          <FormField label={`Amount received (${dst?.currency})`} error={errs.fields.amountIn}>
            <TextInput
              inputMode="decimal"
              className="text-right tabular-nums"
              value={form.amountIn}
              onChange={(e) => set('amountIn', e.target.value)}
            />
          </FormField>
        ) : (
          <FormField label="Date" error={errs.fields.occurredOn}>
            <TextInput type="date" value={form.occurredOn} onChange={(e) => set('occurredOn', e.target.value)} />
          </FormField>
        )}
        <FormField
          label={`Fee${src ? ` (${src.currency})` : ''}`}
          error={errs.fields.fee}
          help="Charged on the sending account"
        >
          <TextInput
            inputMode="decimal"
            className="text-right tabular-nums"
            value={form.fee}
            onChange={(e) => set('fee', e.target.value)}
          />
        </FormField>
        {crossCurrency && (
          <FormField label="Date" error={errs.fields.occurredOn}>
            <TextInput type="date" value={form.occurredOn} onChange={(e) => set('occurredOn', e.target.value)} />
          </FormField>
        )}
      </div>
      <FormField label="Description" help="Optional">
        <TextInput value={form.description} onChange={(e) => set('description', e.target.value)} maxLength={500} />
      </FormField>
      <FormError>
        {generalError(errs, ['fromAccountId', 'toAccountId', 'amountOut', 'amountIn', 'fee', 'occurredOn'])}
      </FormError>
      <Footer onClose={onClose} pending={save.isPending} label="Record transfer" />
    </form>
  );
}

// ── Conversions ────────────────────────────────────────────────────────────

export function ConversionDialog({ open, onClose, from }: { open: boolean; onClose: () => void; from?: string }) {
  return (
    <Dialog open={open} onClose={onClose} title="Convert currency">
      {open && <ConversionForm from={from} onClose={onClose} />}
    </Dialog>
  );
}

function ConversionForm({ from, onClose }: { from?: string; onClose: () => void }) {
  const accounts = useAccountOptions();
  const [mode, setMode] = useState<'amount' | 'rate'>('amount');
  const [form, setForm] = useState({
    fromAccountId: from ?? '',
    toAccountId: '',
    sourceAmount: '',
    destinationAmount: '',
    rate: '',
    fee: '',
    occurredOn: todayISO(),
    description: '',
  });
  const [key] = useState(newIdempotencyKey);
  const refresh = useRefreshFinance();
  const set = (k: keyof typeof form, v: string) => setForm((f) => ({ ...f, [k]: v }));
  const src = accounts.find((a) => a.id === form.fromAccountId);
  const dst = accounts.find((a) => a.id === form.toAccountId);
  const input: FinanceConversionInput | null = useMemo(() => {
    if (!src || !dst || !cleanAmount(form.sourceAmount)) return null;
    const second = mode === 'amount' ? cleanAmount(form.destinationAmount) : cleanAmount(form.rate);
    if (!second) return null;
    return {
      fromAccountId: src.id,
      toAccountId: dst.id,
      sourceAmount: cleanAmount(form.sourceAmount),
      destinationAmount: mode === 'amount' ? second : undefined,
      rate: mode === 'rate' ? second : undefined,
      fee: cleanAmount(form.fee),
      occurredOn: form.occurredOn,
      description: form.description,
    };
  }, [src, dst, form, mode]);
  const debounced = useDebounced(input, 300);
  // The server works out the destination or the actual rate (dryRun).
  const preview = useQuery<FinanceConversion>({
    queryKey: ['finance-preview', 'conversion', debounced],
    enabled: debounced !== null,
    retry: false,
    placeholderData: keepPreviousData,
    queryFn: async ({ signal }) => {
      if (!debounced) throw new Error('nothing to preview');
      return unwrap(await recordFinanceConversion({ ...debounced, dryRun: true }, { signal })) as FinanceConversion;
    },
  });
  const save = useMutation({
    mutationFn: async (body: FinanceConversionInput) =>
      unwrap(await recordFinanceConversion(body, { headers: { 'Idempotency-Key': key } })) as FinanceConversion,
  });
  const errs = fieldErrors(save.error ?? (preview.isError ? preview.error : null));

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

  const p = input && preview.data ? preview.data : undefined;
  return (
    <form onSubmit={submit} className="grid gap-4" noValidate>
      <div className="grid grid-cols-2 gap-3">
        <AccountSelect
          label="From"
          value={form.fromAccountId}
          onChange={(v) => set('fromAccountId', v)}
          accounts={accounts}
          error={errs.fields.fromAccountId}
        />
        <AccountSelect
          label="To"
          value={form.toAccountId}
          onChange={(v) => set('toAccountId', v)}
          accounts={accounts.filter((a) => !src || a.currency !== src.currency)}
          error={errs.fields.toAccountId}
        />
        <FormField label={`Amount converted${src ? ` (${src.currency})` : ''}`} error={errs.fields.sourceAmount}>
          <TextInput
            inputMode="decimal"
            className="text-right tabular-nums"
            value={form.sourceAmount}
            onChange={(e) => set('sourceAmount', e.target.value)}
          />
        </FormField>
        <FormField label="Date" error={errs.fields.occurredOn}>
          <TextInput type="date" value={form.occurredOn} onChange={(e) => set('occurredOn', e.target.value)} />
        </FormField>
      </div>
      <Segmented
        label="What you know"
        value={mode}
        options={[
          { value: 'amount', label: 'Amount received' },
          { value: 'rate', label: 'Rate' },
        ]}
        onChange={setMode}
      />
      <div className="grid grid-cols-2 gap-3">
        {mode === 'amount' ? (
          <FormField label={`Amount received${dst ? ` (${dst.currency})` : ''}`} error={errs.fields.destinationAmount}>
            <TextInput
              inputMode="decimal"
              className="text-right tabular-nums"
              value={form.destinationAmount}
              onChange={(e) => set('destinationAmount', e.target.value)}
            />
          </FormField>
        ) : (
          <FormField
            label={src && dst ? `Rate (1 ${src.currency} = ? ${dst.currency})` : 'Rate'}
            error={errs.fields.rate}
          >
            <TextInput
              inputMode="decimal"
              className="text-right tabular-nums"
              value={form.rate}
              onChange={(e) => set('rate', e.target.value)}
            />
          </FormField>
        )}
        <FormField label={`Fee${src ? ` (${src.currency})` : ''}`} error={errs.fields.fee} help="Its own fee record">
          <TextInput
            inputMode="decimal"
            className="text-right tabular-nums"
            value={form.fee}
            onChange={(e) => set('fee', e.target.value)}
          />
        </FormField>
      </div>
      {p && (
        <Summary>
          {formatMoney(p.sourceAmount, p.sourceCurrency)} becomes{' '}
          {formatMoney(p.destinationAmount, p.destinationCurrency)} at 1 {p.sourceCurrency} = {p.rate}{' '}
          {p.destinationCurrency}
          {!isZeroAmount(p.fee) ? `, plus a ${formatMoney(p.fee, p.sourceCurrency)} fee` : ''}.
        </Summary>
      )}
      <FormError>
        {generalError(errs, [
          'fromAccountId',
          'toAccountId',
          'sourceAmount',
          'destinationAmount',
          'rate',
          'fee',
          'occurredOn',
        ])}
      </FormError>
      <Footer onClose={onClose} pending={save.isPending} label="Record conversion" />
    </form>
  );
}

export function Summary({ children }: { children: ReactNode }) {
  return (
    <output aria-live="polite" className="block rounded-md bg-ink/4 px-3 py-2 text-[13px]">
      {children}
    </output>
  );
}
