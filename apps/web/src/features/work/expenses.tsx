import {
  addExpenseReceipt,
  billExpenses,
  createExpense,
  deleteExpense,
  type Expense,
  type ExpenseBillInputAs,
  type ExpenseBillResult,
  type ExpenseUnbillResult,
  listInvoices,
  removeExpenseReceipt,
  unbillExpense,
  unlinkReconExpense,
  updateExpense,
} from '@invoice-studio/api-client';
import { useQuery } from '@tanstack/react-query';
import { Link, useNavigate } from '@tanstack/react-router';
import { useState } from 'react';
import { Button, Segmented, Select, Switch } from '@/components/ui/controls';
import { FormError, FormField, TextInput } from '@/components/ui/form';
import { Dialog } from '@/components/ui/page';
import { useClientOptions } from '@/features/invoices/pickers';
import { errorMessage, unwrap } from '@/lib/api';
import { formatDate, formatMoney } from '@/lib/format';
import { CurrencySelect } from './currency-select';
import { problemFields, todayISO } from './lib';
import { AttachmentList, UploadButton, useInvalidateWork, useProjectOptions } from './shared';
import { UnbillDialog, unbillNotice } from './unbill-dialog';

/** Records an expense, with an optional receipt uploaded right after. */
export function NewExpenseDialog(props: { open: boolean; onClose: () => void; currency: string }) {
  return <ExpenseFormDialog {...props} />;
}

/** Adds an expense, or edits one that isn't on an invoice. */
function ExpenseFormDialog({
  open,
  onClose,
  currency,
  expense,
  onSaved,
}: {
  open: boolean;
  onClose: () => void;
  currency: string;
  expense?: Expense;
  onSaved?: (e: Expense) => void;
}) {
  const clients = useClientOptions();
  const projects = useProjectOptions();
  const invalidate = useInvalidateWork();
  const [form, setForm] = useState({
    date: expense?.date ?? todayISO(),
    amount: expense?.amount ?? '',
    currency: expense?.currency ?? currency,
    vendor: expense?.vendor ?? '',
    category: expense?.category ?? '',
    description: expense?.description ?? '',
    clientId: expense?.clientId ?? '',
    projectId: expense?.projectId ?? '',
    billable: expense?.billable ?? false,
  });
  // The expense's own client and project stay choosable even if the lists don't
  // include them (archived, or beyond the first page).
  const clientOptions = [...(clients.data ?? [])];
  if (expense?.clientId && !clientOptions.some((c) => c.id === expense.clientId)) {
    clientOptions.push({
      id: expense.clientId,
      name: expense.clientName ?? 'Current client',
    } as (typeof clientOptions)[number]);
  }
  const projectOptions = [...(projects.data ?? [])];
  if (expense?.projectId && !projectOptions.some((p) => p.id === expense.projectId)) {
    projectOptions.push({
      id: expense.projectId,
      name: expense.projectName ?? 'Current project',
      clientName: expense.clientName ?? '',
    } as (typeof projectOptions)[number]);
  }
  const [receipt, setReceipt] = useState<File | null>(null);
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [message, setMessage] = useState<string>();
  const [busy, setBusy] = useState(false);
  const set = <K extends keyof typeof form>(k: K, v: (typeof form)[K]) => setForm((f) => ({ ...f, [k]: v }));

  async function save() {
    setBusy(true);
    setMessage(undefined);
    let created: Expense | undefined;
    const input = { ...form, clientId: form.clientId || undefined, projectId: form.projectId || undefined };
    try {
      if (expense) {
        const updated = (await updateExpense(expense.id, input)).data as Expense;
        await invalidate();
        onSaved?.(updated);
        return;
      }
      created = (await createExpense(input)).data as Expense;
      if (receipt) await addExpenseReceipt(created.id, { file: receipt });
      await invalidate();
      onClose();
    } catch (err) {
      await invalidate();
      if (created) {
        setMessage(`The expense was saved, but the receipt wasn't attached: ${errorMessage(err)}`);
      } else {
        const fields = problemFields(err);
        setErrors(fields);
        setMessage(Object.keys(fields).length ? undefined : errorMessage(err));
      }
    } finally {
      setBusy(false);
    }
  }

  return (
    <Dialog
      open={open}
      onClose={onClose}
      title={expense ? 'Edit expense' : 'Add expense'}
      footer={
        <>
          <Button onClick={onClose}>Cancel</Button>
          <Button variant="primary" onClick={() => void save()} disabled={busy}>
            {busy ? 'Saving…' : expense ? 'Save changes' : 'Add expense'}
          </Button>
        </>
      }
    >
      <div className="grid gap-4">
        <div className="grid grid-cols-3 gap-3">
          <FormField label="Date" error={errors.date}>
            <TextInput type="date" value={form.date} onChange={(e) => set('date', e.target.value)} />
          </FormField>
          <FormField label="Amount" error={errors.amount}>
            <TextInput
              value={form.amount}
              inputMode="decimal"
              className="text-right"
              placeholder="0.00"
              onChange={(e) => set('amount', e.target.value)}
              aria-invalid={!!errors.amount}
            />
          </FormField>
          <FormField label="Currency" error={errors.currency}>
            <CurrencySelect value={form.currency} onChange={(v) => set('currency', v)} />
          </FormField>
        </div>
        <div className="grid grid-cols-2 gap-3">
          <FormField label="Paid to" error={errors.vendor}>
            <TextInput
              value={form.vendor}
              onChange={(e) => set('vendor', e.target.value)}
              aria-invalid={!!errors.vendor}
            />
          </FormField>
          <FormField label="Category" error={errors.category}>
            <TextInput
              value={form.category}
              placeholder="Software, travel…"
              onChange={(e) => set('category', e.target.value)}
            />
          </FormField>
        </div>
        <FormField label="Description" error={errors.description}>
          <TextInput value={form.description} onChange={(e) => set('description', e.target.value)} />
        </FormField>
        <div className="grid grid-cols-2 gap-3">
          <FormField label="Project" error={errors.projectId} help="Optional.">
            {/* A project brings its own client, so picking one clears the client. */}
            <Select
              value={form.projectId}
              onChange={(e) =>
                setForm((f) => ({ ...f, projectId: e.target.value, clientId: e.target.value ? '' : f.clientId }))
              }
            >
              <option value="">No project</option>
              {projectOptions.map((p) => (
                <option key={p.id} value={p.id}>
                  {p.name} · {p.clientName}
                </option>
              ))}
            </Select>
          </FormField>
          <FormField label="Client" error={errors.clientId} help="Taken from the project if left empty.">
            <Select value={form.clientId} onChange={(e) => set('clientId', e.target.value)}>
              <option value="">No client</option>
              {clientOptions.map((c) => (
                <option key={c.id} value={c.id}>
                  {c.name}
                </option>
              ))}
            </Select>
          </FormField>
        </div>
        <Switch
          label="Billable: pass it on to the client"
          checked={form.billable}
          onChange={(v) => set('billable', v)}
        />
        {/* Receipts of a saved expense are managed in its details. */}
        {!expense && (
          <FormField label="Receipt" help="PDF, PNG or JPEG, up to 10 MB. Optional.">
            <input
              type="file"
              accept="application/pdf,image/png,image/jpeg,.pdf,.png,.jpg,.jpeg"
              className="text-[13px]"
              onChange={(e) => setReceipt(e.target.files?.[0] ?? null)}
            />
          </FormField>
        )}
        <FormError>{message}</FormError>
      </div>
    </Dialog>
  );
}

/** One expense: receipts, billing state and actions. */
export function ExpenseDialog({ expense, onClose }: { expense: Expense; onClose: () => void }) {
  const invalidate = useInvalidateWork();
  const [current, setCurrent] = useState(expense);
  const [error, setError] = useState<string>();
  const [unbilling, setUnbilling] = useState(false);
  const [unbillMessage, setUnbillMessage] = useState<string>();
  async function act(fn: () => Promise<{ data: unknown }>, close = false) {
    setError(undefined);
    try {
      const res = await fn();
      if (res?.data) setCurrent(res.data as Expense);
      await invalidate();
      if (close) onClose();
    } catch (err) {
      setError(errorMessage(err));
    }
  }
  const [editing, setEditing] = useState(false);
  const e = current;
  // The form takes the details' place; saving or cancelling comes back here.
  if (editing) {
    return (
      <ExpenseFormDialog
        open
        expense={e}
        currency={e.currency}
        onClose={() => setEditing(false)}
        onSaved={(updated) => {
          setCurrent({ ...updated, receipts: updated.receipts ?? e.receipts });
          setEditing(false);
        }}
      />
    );
  }
  return (
    <Dialog
      open
      onClose={onClose}
      title={e.vendor || e.description || 'Expense'}
      footer={
        <>
          {!e.billed && (
            <Button variant="ghost" className="text-danger" onClick={() => void act(() => deleteExpense(e.id), true)}>
              Delete expense
            </Button>
          )}
          <Button onClick={onClose}>Close</Button>
          {!e.billed && (
            <Button variant="primary" onClick={() => setEditing(true)}>
              Edit
            </Button>
          )}
        </>
      }
    >
      <div className="grid gap-4 text-[13px]">
        <dl className="grid grid-cols-[auto_1fr] gap-x-6 gap-y-1.5">
          <dt className="text-ink-muted">Amount</dt>
          <dd className="tabular-nums">{formatMoney(e.amount, e.currency)}</dd>
          <dt className="text-ink-muted">Date</dt>
          <dd>{formatDate(e.date)}</dd>
          {e.category && (
            <>
              <dt className="text-ink-muted">Category</dt>
              <dd>{e.category}</dd>
            </>
          )}
          {e.description && (
            <>
              <dt className="text-ink-muted">Description</dt>
              <dd>{e.description}</dd>
            </>
          )}
          <dt className="text-ink-muted">For</dt>
          <dd>{[e.clientName, e.projectName].filter(Boolean).join(' · ') || '—'}</dd>
          <dt className="text-ink-muted">Paid from</dt>
          <dd>
            {e.transaction ? (
              <span className="flex flex-wrap items-center gap-2">
                <Link
                  to="/accounts/$accountId"
                  params={{ accountId: e.transaction.accountId }}
                  className="text-accent hover:underline"
                >
                  {e.transaction.accountName}
                </Link>
                <span className="tabular-nums text-ink-muted">
                  {formatMoney(e.transaction.amount, e.transaction.currency)} on {formatDate(e.transaction.date)}
                </span>
                <Button size="sm" variant="ghost" onClick={() => void act(() => unlinkReconExpense(e.id))}>
                  Unlink
                </Button>
              </span>
            ) : (
              <span className="text-ink-muted">Not linked to an account. Link it when you reconcile the account.</span>
            )}
          </dd>
          <dt className="text-ink-muted">Billing</dt>
          <dd>
            {!e.billable ? (
              'Not billable'
            ) : e.billed && e.invoiceId ? (
              <span>
                On{' '}
                <Link
                  to="/invoices/$invoiceId"
                  params={{ invoiceId: e.invoiceId }}
                  className="text-accent hover:underline"
                >
                  {e.invoiceNumber ?? 'a draft invoice'}
                </Link>{' '}
                as a {e.billedAs === 'charge' ? 'charge' : 'line'}
              </span>
            ) : (
              'Billable, not invoiced yet'
            )}
          </dd>
        </dl>
        {e.billed && e.invoiceStatus !== 'issued' && (
          <div className="flex items-center justify-between gap-3 rounded-md bg-ink/5 px-3 py-2">
            <span className="text-ink-muted">Make it unbilled again, and optionally remove it from the draft.</span>
            <Button size="sm" onClick={() => setUnbilling(true)}>
              Take off the invoice
            </Button>
          </div>
        )}
        {unbillMessage && (
          <p role="status" className="text-ink-muted">
            {unbillMessage}
          </p>
        )}
        {unbilling && (
          <UnbillDialog
            open
            what="expense"
            draft={e.invoiceStatus === 'draft'}
            onClose={() => setUnbilling(false)}
            onConfirm={async (removeLine) => {
              const res = await unbillExpense(e.id, { removeLine });
              const body = res.data as ExpenseUnbillResult;
              setCurrent(body.expense);
              await invalidate();
              setUnbillMessage(unbillNotice(body.line, 'expense'));
            }}
          />
        )}
        <div className="grid gap-2">
          <h3 className="text-[13px] font-medium">Receipts</h3>
          {e.receipts.length === 0 && <p className="text-ink-muted">No receipt attached.</p>}
          <AttachmentList
            label="Receipts"
            files={e.receipts}
            onRemove={(fileId) => void act(() => removeExpenseReceipt(e.id, fileId))}
          />
          <UploadButton
            label="Attach receipt"
            upload={async (file) => {
              const res = await addExpenseReceipt(e.id, { file });
              setCurrent(res.data as Expense);
              await invalidate();
            }}
          />
        </div>
        <FormError>{error}</FormError>
      </div>
    </Dialog>
  );
}

/** Adds the chosen billable expenses to a client's draft invoice, or a new one. */
export function BillExpensesDialog({ expenses, onClose }: { expenses: Expense[]; onClose: () => void }) {
  const navigate = useNavigate();
  const invalidate = useInvalidateWork();
  const clientId = expenses[0]?.clientId ?? '';
  const currency = expenses[0]?.currency ?? '';
  const [target, setTarget] = useState('');
  const [as, setAs] = useState<ExpenseBillInputAs>('line');
  const [message, setMessage] = useState<string>();
  const [busy, setBusy] = useState(false);
  const drafts = useQuery({
    queryKey: ['/api/v1/invoices', 'drafts-for', clientId],
    queryFn: async ({ signal }) =>
      unwrap(await listInvoices({ status: 'draft', client: clientId, limit: 50 }, { signal })).items.filter(
        (i) => i.currency === currency,
      ),
    enabled: !!clientId,
  });
  const mixed = expenses.some((e) => e.clientId !== clientId || e.currency !== currency);

  async function bill() {
    setBusy(true);
    setMessage(undefined);
    try {
      const res = unwrap(
        await billExpenses({ expenseIds: expenses.map((e) => e.id), invoiceId: target || undefined, as }),
      ) as ExpenseBillResult;
      await invalidate();
      onClose();
      await navigate({ to: '/invoices/$invoiceId', params: { invoiceId: res.invoice.id } });
    } catch (err) {
      setMessage(errorMessage(err));
    } finally {
      setBusy(false);
    }
  }

  return (
    <Dialog
      open
      onClose={onClose}
      title="Add to invoice"
      footer={
        <>
          <Button onClick={onClose}>Cancel</Button>
          <Button variant="primary" disabled={busy || mixed} onClick={() => void bill()}>
            {target ? 'Add to draft' : 'Create invoice draft'}
          </Button>
        </>
      }
    >
      <div className="grid gap-4 text-[13px]">
        {mixed ? (
          <FormError>
            The chosen expenses are for different clients or currencies. Choose expenses for one client in one currency.
          </FormError>
        ) : (
          <p>
            {expenses.length === 1 ? 'This expense goes' : `These ${expenses.length} expenses go`} on an invoice for{' '}
            {expenses[0]?.clientName} and {expenses.length === 1 ? 'is' : 'are'} marked billed.
          </p>
        )}
        <FormField label="Invoice">
          <Select value={target} onChange={(e) => setTarget(e.target.value)}>
            <option value="">A new draft</option>
            {(drafts.data ?? []).map((i) => (
              <option key={i.id} value={i.id}>
                Draft {i.title} · {formatMoney(i.total, i.currency)}
              </option>
            ))}
          </Select>
        </FormField>
        <div className="grid content-start gap-1.5">
          <span className="text-[12px] font-medium">Add as</span>
          <Segmented<ExpenseBillInputAs>
            label="Add as"
            value={as}
            options={[
              { value: 'line', label: 'Line items' },
              { value: 'charge', label: 'Charges (not taxed)' },
            ]}
            onChange={setAs}
          />
        </div>
        <FormError>{message}</FormError>
      </div>
    </Dialog>
  );
}
