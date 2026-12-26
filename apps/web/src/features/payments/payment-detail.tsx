import {
  type PaymentAllocation,
  type PaymentDetail as PaymentDetailData,
  useAllocatePayment,
  useGetPayment,
  useListOpenInvoices,
  useRemovePaymentAllocation,
  useUpdatePayment,
  useVoidPayment,
} from '@invoice-studio/api-client';
import { Link } from '@tanstack/react-router';
import { ArrowLeft, X } from 'lucide-react';
import { useId, useState } from 'react';
import { Button, Select } from '@/components/ui/controls';
import { FormError, FormField, TextArea, TextInput } from '@/components/ui/form';
import { Badge, PageBody, PageHeader } from '@/components/ui/page';
import { Table, Td, Th } from '@/components/ui/table';
import { PaymentSettlements } from '@/features/finance/payment-settlements';
import { errorMessage, unwrap } from '@/lib/api';
import { formatDate, formatMoney } from '@/lib/format';
import { ConfirmDialog } from './confirm-dialog';
import { fieldErrors, isZero, normalizeAmount, paymentMethods, statusLabels } from './model';
import { useRefreshAfterPayment } from './queries';

export function PaymentDetail({ paymentId }: { paymentId: string }) {
  const query = useGetPayment(paymentId);
  const p = query.data ? unwrap(query.data) : undefined;

  const back = (
    <Link to="/payments" className="inline-flex items-center gap-1 text-[13px] text-ink-muted hover:text-ink">
      <ArrowLeft className="size-3.5" aria-hidden /> Payments
    </Link>
  );
  if (query.isPending) {
    return <PageBody>{back}</PageBody>;
  }
  if (!p) {
    return (
      <PageBody className="grid gap-4">
        {back}
        <FormError>
          {query.error ? errorMessage(query.error) : 'Payment not found.'} Go back to the payments list.
        </FormError>
      </PageBody>
    );
  }
  return <Loaded p={p} back={back} />;
}

function Loaded({ p, back }: { p: PaymentDetailData; back: React.ReactNode }) {
  const [dialog, setDialog] = useState<'void' | 'edit' | 'apply' | null>(null);
  const [removing, setRemoving] = useState<PaymentAllocation | null>(null);
  const refresh = useRefreshAfterPayment();
  const remove = useRemovePaymentAllocation({
    mutation: {
      onSuccess: async () => {
        await refresh();
        setRemoving(null);
      },
    },
  });
  const voided = p.status === 'voided';
  const s = statusLabels[p.status] ?? { label: p.status, tone: 'neutral' as const };
  const hasCredit = !voided && !isZero(p.unallocated);

  return (
    <>
      <PageHeader
        title={
          <span className="flex items-center gap-3">
            <span className={voided ? 'tabular-nums line-through decoration-1' : 'tabular-nums'}>
              {formatMoney(p.amount, p.currency)}
            </span>
            <Badge tone={s.tone}>{s.label}</Badge>
          </span>
        }
        description={
          <>
            From {p.clientName}, received {formatDate(p.receivedOn)}
          </>
        }
        actions={
          !voided && (
            <>
              <Button onClick={() => setDialog('edit')}>Edit details</Button>
              <Button onClick={() => setDialog('void')}>Void payment</Button>
            </>
          )
        }
      />
      <PageBody className="grid max-w-4xl gap-8">
        {back}

        {voided && (
          <div role="status" className="rounded-md bg-danger-soft px-3 py-2 text-[13px] text-danger">
            Voided on {formatDate(p.voidedAt)}: {p.voidReason}. It no longer counts towards any invoice or the client's
            credit.
          </div>
        )}

        <dl className="m-0 grid grid-cols-[9rem_1fr] gap-x-6 gap-y-2 text-[13px] sm:grid-cols-[9rem_1fr_9rem_1fr]">
          <dt className="text-ink-muted">Method</dt>
          <dd className="m-0">{p.method || '—'}</dd>
          <dt className="text-ink-muted">Reference</dt>
          <dd className="m-0 break-all">{p.reference || '—'}</dd>
          <dt className="text-ink-muted">Applied to invoices</dt>
          <dd className="m-0 tabular-nums">{formatMoney(p.allocated, p.currency)}</dd>
          <dt className="text-ink-muted">Client credit left</dt>
          <dd className="m-0 tabular-nums font-medium">{formatMoney(p.unallocated, p.currency)}</dd>
          {p.notes && (
            <>
              <dt className="text-ink-muted">Notes</dt>
              <dd className="m-0 whitespace-pre-line sm:col-span-3">{p.notes}</dd>
            </>
          )}
        </dl>

        <section className="grid gap-3">
          <div className="flex items-center justify-between gap-3">
            <h2 className="text-[15px] font-semibold">Applied to</h2>
            {hasCredit && (
              <Button size="sm" variant="primary" onClick={() => setDialog('apply')}>
                Apply {formatMoney(p.unallocated, p.currency)} credit to an invoice
              </Button>
            )}
          </div>
          {p.allocations.length === 0 ? (
            <p className="text-[13px] text-ink-muted">
              {voided
                ? 'This payment was not applied to any invoice.'
                : 'Not applied to any invoice yet. The whole amount is client credit.'}
            </p>
          ) : (
            <Table>
              <thead>
                <tr>
                  <Th>Invoice</Th>
                  <Th>Applied on</Th>
                  <Th className="text-right">Amount</Th>
                  <Th className="w-10" />
                </tr>
              </thead>
              <tbody>
                {p.allocations.map((a) => (
                  <tr key={a.id} className={a.released ? 'text-ink-muted' : undefined}>
                    <Td>
                      <Link
                        to="/invoices/$invoiceId"
                        params={{ invoiceId: a.invoiceId }}
                        className="font-medium hover:underline"
                      >
                        {a.invoiceNumber || 'Invoice'}
                      </Link>
                      {a.released && <span className="ml-2 text-[12px]">released when voided</span>}
                    </Td>
                    <Td>{formatDate(a.createdAt)}</Td>
                    <Td className={a.released ? 'text-right tabular-nums line-through' : 'text-right tabular-nums'}>
                      {formatMoney(a.amount, a.currency)}
                    </Td>
                    <Td className="py-1.5">
                      {!voided && (
                        <Button
                          size="icon"
                          variant="ghost"
                          aria-label={`Remove from ${a.invoiceNumber}`}
                          title="Remove from this invoice"
                          onClick={() => {
                            remove.reset();
                            setRemoving(a);
                          }}
                        >
                          <X className="size-3.5" aria-hidden />
                        </Button>
                      )}
                    </Td>
                  </tr>
                ))}
              </tbody>
            </Table>
          )}
        </section>

        <PaymentSettlements paymentId={p.id} voided={voided} />
      </PageBody>

      <VoidDialog p={p} open={dialog === 'void'} onClose={() => setDialog(null)} />
      {dialog === 'edit' && <EditDialog p={p} onClose={() => setDialog(null)} />}
      {dialog === 'apply' && <ApplyDialog p={p} onClose={() => setDialog(null)} />}
      <ConfirmDialog
        open={removing !== null}
        title="Remove from invoice"
        confirmLabel="Remove"
        pending={remove.isPending}
        error={remove.error ? errorMessage(remove.error) : null}
        onClose={() => setRemoving(null)}
        onConfirm={() => removing && remove.mutate({ id: p.id, allocationId: removing.id })}
      >
        {removing && (
          <p>
            {removing.invoiceNumber} will owe {formatMoney(removing.amount, removing.currency)} again, and that amount
            becomes client credit on this payment.
          </p>
        )}
      </ConfirmDialog>
    </>
  );
}

function VoidDialog({ p, open, onClose }: { p: PaymentDetailData; open: boolean; onClose: () => void }) {
  const [reason, setReason] = useState('');
  const refresh = useRefreshAfterPayment();
  const voidPayment = useVoidPayment({
    mutation: {
      onSuccess: async () => {
        await refresh();
        onClose();
      },
    },
  });
  const active = p.allocations.filter((a) => !a.released);
  return (
    <ConfirmDialog
      open={open}
      title="Void payment"
      confirmLabel="Void payment"
      danger
      pending={voidPayment.isPending}
      disabled={reason.trim() === ''}
      error={voidPayment.error ? errorMessage(voidPayment.error) : null}
      onClose={onClose}
      onConfirm={() => voidPayment.mutate({ id: p.id, data: { reason: reason.trim() } })}
    >
      <p>
        Use this when the money didn't arrive or was sent back.{' '}
        {active.length > 0
          ? `${active.map((a) => a.invoiceNumber).join(', ')} will owe ${formatMoney(p.allocated, p.currency)} again.`
          : 'It is not applied to any invoice.'}{' '}
        The payment stays on record, marked as voided.
      </p>
      <FormField label="Reason" help="For example: payment bounced, recorded twice">
        <TextInput value={reason} onChange={(e) => setReason(e.target.value)} maxLength={500} autoFocus />
      </FormField>
    </ConfirmDialog>
  );
}

function EditDialog({ p, onClose }: { p: PaymentDetailData; onClose: () => void }) {
  const [f, setF] = useState({
    receivedOn: p.receivedOn,
    method: p.method,
    reference: p.reference,
    notes: p.notes,
    amount: p.amount,
  });
  const refresh = useRefreshAfterPayment();
  const update = useUpdatePayment({
    mutation: {
      onSuccess: async () => {
        await refresh();
        onClose();
      },
    },
  });
  const methodsId = useId();
  const locked = p.allocations.length > 0;
  const errs = fieldErrors(update.error);
  return (
    <ConfirmDialog
      open
      title="Edit payment"
      confirmLabel="Save changes"
      pending={update.isPending}
      error={errs.message}
      onClose={onClose}
      onConfirm={() =>
        update.mutate({
          id: p.id,
          data: {
            receivedOn: f.receivedOn,
            method: f.method,
            reference: f.reference,
            notes: f.notes,
            ...(locked ? {} : { amount: normalizeAmount(f.amount) }),
          },
        })
      }
    >
      <div className="grid grid-cols-2 gap-3">
        <FormField
          label={`Amount (${p.currency})`}
          error={errs.fields.amount}
          help={locked ? 'Remove it from its invoices to change the amount.' : undefined}
        >
          <TextInput
            inputMode="decimal"
            className="text-right tabular-nums"
            value={f.amount}
            disabled={locked}
            onChange={(e) => setF({ ...f, amount: e.target.value })}
          />
        </FormField>
        <FormField label="Received on" error={errs.fields.receivedOn}>
          <TextInput type="date" value={f.receivedOn} onChange={(e) => setF({ ...f, receivedOn: e.target.value })} />
        </FormField>
        <FormField label="Method">
          <TextInput
            list={methodsId}
            value={f.method}
            maxLength={100}
            onChange={(e) => setF({ ...f, method: e.target.value })}
          />
          <datalist id={methodsId}>
            {paymentMethods.map((m) => (
              <option key={m} value={m} />
            ))}
          </datalist>
        </FormField>
        <FormField label="Reference">
          <TextInput value={f.reference} maxLength={200} onChange={(e) => setF({ ...f, reference: e.target.value })} />
        </FormField>
      </div>
      <FormField label="Notes" help="Private, never printed">
        <TextArea rows={2} value={f.notes} maxLength={2000} onChange={(e) => setF({ ...f, notes: e.target.value })} />
      </FormField>
    </ConfirmDialog>
  );
}

function ApplyDialog({ p, onClose }: { p: PaymentDetailData; onClose: () => void }) {
  const open = useListOpenInvoices({ clientId: p.clientId, currency: p.currency });
  const invoices = open.data ? unwrap(open.data) : [];
  const [invoiceId, setInvoiceId] = useState('');
  const [amount, setAmount] = useState('');
  const refresh = useRefreshAfterPayment();
  const allocate = useAllocatePayment({
    mutation: {
      onSuccess: async () => {
        await refresh();
        onClose();
      },
    },
  });
  const chosen = invoices.find((i) => i.id === invoiceId);
  const errs = fieldErrors(allocate.error);
  return (
    <ConfirmDialog
      open
      title="Apply credit to an invoice"
      confirmLabel="Apply credit"
      pending={allocate.isPending}
      disabled={!invoiceId}
      error={errs.message}
      onClose={onClose}
      onConfirm={() =>
        allocate.mutate({
          id: p.id,
          data: { invoiceId, ...(normalizeAmount(amount) ? { amount: normalizeAmount(amount) } : {}) },
        })
      }
    >
      <p>
        This payment has {formatMoney(p.unallocated, p.currency)} of credit. Choose an open {p.currency} invoice from{' '}
        {p.clientName}.
      </p>
      {open.isPending ? (
        <p className="text-ink-muted">Loading open invoices…</p>
      ) : invoices.length === 0 ? (
        <p className="text-ink-muted">
          {p.clientName} has no open {p.currency} invoices. The credit stays on this payment until there is one.
        </p>
      ) : (
        <div className="grid grid-cols-[1fr_8rem] gap-3">
          <FormField label="Invoice" error={errs.fields.invoiceId}>
            <Select value={invoiceId} onChange={(e) => setInvoiceId(e.target.value)}>
              <option value="">Choose an invoice…</option>
              {invoices.map((i) => (
                <option key={i.id} value={i.id}>
                  {i.number}: {formatMoney(i.balance, i.currency)} due
                </option>
              ))}
            </Select>
          </FormField>
          <FormField label="Amount" error={errs.fields.amount}>
            <TextInput
              inputMode="decimal"
              className="text-right tabular-nums"
              placeholder="As much as fits"
              value={amount}
              onChange={(e) => setAmount(e.target.value)}
            />
          </FormField>
        </div>
      )}
      {chosen && !amount && (
        <p className="text-ink-muted">
          Leave the amount empty to apply as much as {chosen.number} needs, up to the credit available.
        </p>
      )}
    </ConfirmDialog>
  );
}
