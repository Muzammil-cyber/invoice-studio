import {
  billWorkLogs,
  createWorkLog,
  deleteWorkLog,
  unbillWorkLog,
  type WorkBillInputGroupBy,
  type WorkBillResult,
  type WorkLog,
  type WorkLogTotal,
  type WorkLogUnbillResult,
} from '@invoice-studio/api-client';
import { Link, useNavigate } from '@tanstack/react-router';
import { Trash2, Undo2 } from 'lucide-react';
import { useState } from 'react';
import { Button, Segmented, Select, Switch } from '@/components/ui/controls';
import { FormError, FormField, TextInput } from '@/components/ui/form';
import { Badge, Dialog } from '@/components/ui/page';
import { Table, Td, Th } from '@/components/ui/table';
import { errorMessage } from '@/lib/api';
import { formatDate, formatMoney } from '@/lib/format';
import { CurrencySelect } from './currency-select';
import { formatQuantity, problemFields, todayISO } from './lib';
import { useInvalidateWork, useProjectOptions } from './shared';
import { UnbillDialog, unbillNotice } from './unbill-dialog';

/** One-line time entry: project, date, hours, what you did. Enter saves. */
export function QuickEntry({ projectId, defaultDate }: { projectId?: string; defaultDate?: string }) {
  const projects = useProjectOptions();
  const invalidate = useInvalidateWork();
  const [form, setForm] = useState({
    projectId: projectId ?? '',
    date: defaultDate ?? todayISO(),
    quantity: '',
    description: '',
    rate: '',
    billable: true,
  });
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [message, setMessage] = useState<string>();
  const [busy, setBusy] = useState(false);
  const set = <K extends keyof typeof form>(k: K, v: (typeof form)[K]) => setForm((f) => ({ ...f, [k]: v }));

  async function save() {
    setBusy(true);
    setMessage(undefined);
    try {
      await createWorkLog({
        projectId: form.projectId,
        date: form.date,
        quantity: form.quantity,
        description: form.description,
        billable: form.billable,
        rate: form.rate.trim() || undefined,
      });
      setForm((f) => ({ ...f, quantity: '', description: '' }));
      setErrors({});
      await invalidate();
    } catch (err) {
      const fields = problemFields(err);
      setErrors(fields);
      setMessage(Object.keys(fields).length ? undefined : errorMessage(err));
    } finally {
      setBusy(false);
    }
  }

  const fieldErr = Object.entries(errors).map(([k, v]) => `${labelFor(k)}: ${v}`);
  return (
    <form
      aria-label="Log time"
      className="grid gap-2 rounded-lg border border-line bg-panel p-3"
      onSubmit={(e) => {
        e.preventDefault();
        void save();
      }}
    >
      <div className="grid grid-cols-[minmax(0,1.2fr)_140px_90px_minmax(0,2fr)_90px_auto] items-end gap-2">
        {projectId ? (
          <div className="grid gap-1.5 text-[12px] text-ink-muted">
            <span>Project</span>
            <span className="truncate pb-1.5 text-[13px] text-ink">
              {projects.data?.find((p) => p.id === projectId)?.name ?? 'This project'}
            </span>
          </div>
        ) : (
          <FormField label="Project">
            <Select
              value={form.projectId}
              onChange={(e) => set('projectId', e.target.value)}
              aria-invalid={!!errors.projectId}
            >
              <option value="">Choose a project</option>
              {(projects.data ?? []).map((p) => (
                <option key={p.id} value={p.id}>
                  {p.name} · {p.clientName}
                </option>
              ))}
            </Select>
          </FormField>
        )}
        <FormField label="Date">
          <TextInput
            type="date"
            value={form.date}
            onChange={(e) => set('date', e.target.value)}
            aria-invalid={!!errors.date}
          />
        </FormField>
        <FormField label="Hours">
          <TextInput
            value={form.quantity}
            placeholder="1:30"
            inputMode="decimal"
            className="text-right"
            onChange={(e) => set('quantity', e.target.value)}
            aria-invalid={!!errors.quantity}
          />
        </FormField>
        <FormField label="What you did">
          <TextInput value={form.description} onChange={(e) => set('description', e.target.value)} />
        </FormField>
        <FormField label="Rate">
          <TextInput
            value={form.rate}
            placeholder="Project's"
            inputMode="decimal"
            className="text-right"
            onChange={(e) => set('rate', e.target.value)}
            aria-invalid={!!errors.rate}
          />
        </FormField>
        <Button type="submit" variant="primary" disabled={busy}>
          Log time
        </Button>
      </div>
      <div className="flex items-center justify-between gap-4">
        <div className="w-36">
          <Switch label="Billable" checked={form.billable} onChange={(v) => set('billable', v)} />
        </div>
        <span className="text-[12px] text-ink-muted">Hours as 1.5 or 1:30. Enter saves.</span>
      </div>
      {fieldErr.length > 0 && <p className="text-[12px] text-danger">{fieldErr.join('; ')}</p>}
      <FormError>{message}</FormError>
    </form>
  );
}

const labelFor = (k: string) =>
  ({ projectId: 'Project', date: 'Date', quantity: 'Hours', rate: 'Rate', description: 'Description' })[k] ?? k;

/** Logged work with its billing state. */
export function WorkLogTable({ items, showProject = true }: { items: WorkLog[]; showProject?: boolean }) {
  const invalidate = useInvalidateWork();
  const [error, setError] = useState<string>();
  const [notice, setNotice] = useState<string>();
  const [unbilling, setUnbilling] = useState<WorkLog>();
  async function act(fn: () => Promise<unknown>) {
    setError(undefined);
    setNotice(undefined);
    try {
      await fn();
      await invalidate();
    } catch (err) {
      setError(errorMessage(err));
    }
  }
  return (
    <div className="grid gap-2">
      <FormError>{error}</FormError>
      {notice && (
        <p role="status" className="text-[13px] text-ink-muted">
          {notice}
        </p>
      )}
      {unbilling && (
        <UnbillDialog
          open
          what="entry"
          draft={unbilling.invoiceStatus === 'draft'}
          onClose={() => setUnbilling(undefined)}
          onConfirm={async (removeLine) => {
            const res = await unbillWorkLog(unbilling.id, { removeLine });
            const body = res.data as WorkLogUnbillResult;
            await invalidate();
            setNotice(unbillNotice(body.line, 'entry'));
          }}
        />
      )}
      <div className="overflow-x-auto rounded-lg border border-line bg-panel">
        <Table aria-label="Time entries">
          <thead>
            <tr>
              <Th>Date</Th>
              {showProject && <Th>Project</Th>}
              <Th>Description</Th>
              <Th className="text-right">Time</Th>
              <Th className="text-right">Amount</Th>
              <Th>Billing</Th>
              <Th />
            </tr>
          </thead>
          <tbody>
            {items.map((w) => (
              <tr key={w.id}>
                <Td className="whitespace-nowrap">{formatDate(w.date)}</Td>
                {showProject && (
                  <Td>
                    <Link
                      to="/projects/$projectId"
                      params={{ projectId: w.projectId }}
                      className="hover:text-accent hover:underline"
                    >
                      {w.projectName}
                    </Link>
                    <div className="text-[12px] text-ink-muted">{w.clientName}</div>
                  </Td>
                )}
                <Td>{w.description || <span className="text-ink-muted">—</span>}</Td>
                <Td className="text-right tabular-nums whitespace-nowrap">{formatQuantity(w.quantity, w.unit)}</Td>
                <Td className="text-right tabular-nums">
                  {w.billable ? formatMoney(w.amount, w.currency) : <span className="text-ink-muted">—</span>}
                </Td>
                <Td>
                  {!w.billable ? (
                    <Badge>Not billable</Badge>
                  ) : w.billed && w.invoiceId ? (
                    <Link
                      to="/invoices/$invoiceId"
                      params={{ invoiceId: w.invoiceId }}
                      className="text-[12px] text-accent hover:underline"
                    >
                      Billed · {w.invoiceNumber ?? 'draft invoice'}
                    </Link>
                  ) : (
                    <Badge tone="warn">Unbilled</Badge>
                  )}
                </Td>
                <Td className="text-right whitespace-nowrap">
                  {w.billed && w.invoiceStatus !== 'issued' && (
                    <Button
                      variant="ghost"
                      size="icon"
                      title="Take off the invoice"
                      aria-label={`Take ${w.date} entry off the invoice`}
                      onClick={() => setUnbilling(w)}
                    >
                      <Undo2 className="size-3.5" />
                    </Button>
                  )}
                  {!w.billed && (
                    <Button
                      variant="ghost"
                      size="icon"
                      title="Delete entry"
                      aria-label={`Delete ${w.date} entry`}
                      onClick={() => void act(() => deleteWorkLog(w.id))}
                    >
                      <Trash2 className="size-3.5" />
                    </Button>
                  )}
                </Td>
              </tr>
            ))}
          </tbody>
        </Table>
      </div>
    </div>
  );
}

/** Per-unit totals as a short line, e.g. "12.5 hrs · $750.00 billable · $300.00 unbilled". */
export function WorkTotals({ totals }: { totals: WorkLogTotal[] }) {
  if (!totals.length) return <span className="text-ink-muted">Nothing logged</span>;
  return (
    <div className="grid gap-0.5">
      {totals.map((t) => (
        <div key={`${t.unit}-${t.currency}`} className="tabular-nums">
          <strong>{formatQuantity(t.quantity, t.unit)}</strong>
          <span className="text-ink-muted"> · {formatMoney(t.billableAmount, t.currency)} billable · </span>
          <span>{formatMoney(t.unbilledAmount, t.currency)} unbilled</span>
        </div>
      ))}
    </div>
  );
}

/** Puts unbilled work on a new invoice draft and opens it. */
export function BillWorkDialog({
  open,
  onClose,
  projectId,
  clientId,
  title,
}: {
  open: boolean;
  onClose: () => void;
  projectId?: string;
  clientId?: string;
  title: string;
}) {
  const navigate = useNavigate();
  const invalidate = useInvalidateWork();
  const [groupBy, setGroupBy] = useState<WorkBillInputGroupBy>('project');
  const [to, setTo] = useState('');
  const [currency, setCurrency] = useState('');
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [message, setMessage] = useState<string>();
  const [busy, setBusy] = useState(false);

  async function bill() {
    setBusy(true);
    setMessage(undefined);
    try {
      const res = (
        await billWorkLogs({
          projectId,
          clientId,
          groupBy,
          to: to || undefined,
          currency: currency || undefined,
        })
      ).data as WorkBillResult;
      await invalidate();
      onClose();
      await navigate({ to: '/invoices/$invoiceId', params: { invoiceId: res.invoice.id } });
    } catch (err) {
      const fields = problemFields(err);
      setErrors(fields);
      setMessage(errorMessage(err));
    } finally {
      setBusy(false);
    }
  }

  return (
    <Dialog
      open={open}
      onClose={onClose}
      title={title}
      footer={
        <>
          <Button onClick={onClose}>Cancel</Button>
          <Button variant="primary" onClick={() => void bill()} disabled={busy}>
            {busy ? 'Creating…' : 'Create invoice draft'}
          </Button>
        </>
      }
    >
      <div className="grid gap-4 text-[13px]">
        <p>
          Billable work that isn't on an invoice yet goes onto a new invoice draft, and is marked billed. Deleting the
          draft unbills it again.
        </p>
        <div className="grid content-start gap-1.5">
          <span className="text-[12px] font-medium">Lines</span>
          <Segmented<WorkBillInputGroupBy>
            label="Lines"
            value={groupBy}
            options={[
              { value: 'project', label: 'One per project and rate' },
              { value: 'entry', label: 'One per entry' },
            ]}
            onChange={setGroupBy}
          />
        </div>
        <div className="grid grid-cols-2 gap-3">
          <FormField label="Work up to" help="Leave empty for all unbilled work." error={errors.to}>
            <TextInput type="date" value={to} onChange={(e) => setTo(e.target.value)} />
          </FormField>
          <FormField label="Currency" help="Only needed for work in several currencies." error={errors.currency}>
            <CurrencySelect value={currency} onChange={setCurrency} allowEmpty label="Bill currency" />
          </FormField>
        </div>
        <FormError>{message}</FormError>
      </div>
    </Dialog>
  );
}
