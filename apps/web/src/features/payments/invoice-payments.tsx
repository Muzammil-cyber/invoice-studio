// The payments panel on the invoice page: what has been paid, what is left,
// recording a payment and applying client credit. Keep this signature: the
// invoice page renders it as is.
import {
  type InvoicePayment,
  useApplyClientCredit,
  useListInvoicePayments,
  useRemovePaymentAllocation,
} from '@invoice-studio/api-client';
import { Link } from '@tanstack/react-router';
import { LoaderCircle, Plus, X } from 'lucide-react';
import { useState } from 'react';
import { Button } from '@/components/ui/controls';
import { FormError } from '@/components/ui/form';
import { errorMessage, unwrap } from '@/lib/api';
import { formatDate, formatMoney } from '@/lib/format';
import { ConfirmDialog } from './confirm-dialog';
import { isZero } from './model';
import { useRefreshAfterPayment } from './queries';
import { RecordPaymentDialog } from './record-payment-dialog';

export type InvoicePaymentsProps = {
  invoiceId: string;
  /** Invoice status: payments can only be applied to issued invoices. */
  status: 'draft' | 'issued' | 'void';
  currency: string;
  /** Decimal strings from the server. */
  total: string;
  amountPaid: string;
  balance: string;
  clientId: string;
  businessProfileId?: string;
};

export function InvoicePayments(props: InvoicePaymentsProps) {
  if (props.status === 'void') return null;
  if (props.status === 'draft') {
    return (
      <section aria-label="Payments" className="text-[13px] text-ink-muted">
        Payments can be recorded once the invoice is issued.
      </section>
    );
  }
  return <IssuedInvoicePayments {...props} />;
}

function IssuedInvoicePayments({
  invoiceId,
  currency,
  total,
  amountPaid,
  balance,
  clientId,
  businessProfileId,
}: InvoicePaymentsProps) {
  const query = useListInvoicePayments(invoiceId);
  const data = query.data ? unwrap(query.data) : undefined;
  const refresh = useRefreshAfterPayment();
  const [recording, setRecording] = useState(false);
  const [removing, setRemoving] = useState<InvoicePayment | null>(null);

  // The server's latest numbers, falling back to the invoice page's while loading.
  const cur = data?.currency ?? currency;
  const totals = {
    total: data?.total ?? total,
    paid: data?.amountPaid ?? amountPaid,
    balance: data?.balance ?? balance,
  };
  const credit = data?.availableCredit;
  const paidInFull = isZero(totals.balance);

  const apply = useApplyClientCredit({ mutation: { onSuccess: () => refresh() } });
  const remove = useRemovePaymentAllocation({
    mutation: {
      onSuccess: async () => {
        await refresh();
        setRemoving(null);
      },
    },
  });

  return (
    <section aria-labelledby={`payments-${invoiceId}`} className="grid gap-4">
      <header className="flex flex-wrap items-center justify-between gap-2">
        <h2 id={`payments-${invoiceId}`} className="text-[15px] font-semibold">
          Payments
        </h2>
        <div className="flex flex-wrap gap-2">
          {credit && !isZero(credit) && !paidInFull && (
            <Button
              size="sm"
              disabled={apply.isPending}
              onClick={() => apply.mutate({ id: clientId, data: { invoiceId } })}
              title="Applies as much of the client's credit as this invoice needs, oldest payments first"
            >
              {apply.isPending && <LoaderCircle className="size-3.5 animate-spin" aria-hidden />}
              Apply credit ({formatMoney(credit, cur)} available)
            </Button>
          )}
          {!paidInFull && (
            <Button size="sm" variant="primary" onClick={() => setRecording(true)}>
              <Plus className="size-3.5" aria-hidden />
              Record payment
            </Button>
          )}
        </div>
      </header>

      {/* Two columns with the balance on its own row, so large amounts and long
          currency symbols fit the side panel without pushing it wider. */}
      <dl className="m-0 grid grid-cols-2 gap-px overflow-hidden rounded-md border border-line bg-line text-[13px]">
        <Figure label="Total" value={formatMoney(totals.total, cur)} />
        <Figure label="Paid" value={formatMoney(totals.paid, cur)} />
        <Figure
          label="Balance due"
          value={formatMoney(totals.balance, cur)}
          strong={!paidInFull}
          className="col-span-2"
        />
      </dl>

      <FormError>{apply.error ? errorMessage(apply.error) : null}</FormError>

      {query.isPending ? (
        <p className="text-[13px] text-ink-muted">Loading payments…</p>
      ) : query.isError ? (
        <FormError>Payments could not be loaded: {errorMessage(query.error)}</FormError>
      ) : data && data.payments.length === 0 ? (
        <p className="text-[13px] text-ink-muted">No payments yet. Record one when the money arrives.</p>
      ) : (
        <ul className="m-0 grid list-none p-0 text-[13px]">
          {data?.payments.map((p) => (
            <li
              key={p.allocationId}
              className="group grid grid-cols-[6.5rem_1fr_auto_auto] items-center gap-3 border-b border-line py-2 last:border-b-0"
            >
              <span className="text-ink-muted">{formatDate(p.receivedOn)}</span>
              <Link
                to="/payments/$paymentId"
                params={{ paymentId: p.paymentId }}
                className="min-w-0 truncate hover:underline"
              >
                {[p.method || 'Payment', p.reference].filter(Boolean).join(', ')}
              </Link>
              <span className="tabular-nums">{formatMoney(p.amount, cur)}</span>
              <Button
                size="icon"
                variant="ghost"
                aria-label={`Remove the ${formatMoney(p.amount, cur)} payment from ${formatDate(p.receivedOn)}`}
                title="Remove from this invoice"
                className="opacity-60 group-hover:opacity-100 focus-visible:opacity-100"
                onClick={() => {
                  remove.reset();
                  setRemoving(p);
                }}
              >
                <X className="size-3.5" aria-hidden />
              </Button>
            </li>
          ))}
        </ul>
      )}

      <RecordPaymentDialog
        open={recording}
        onClose={() => setRecording(false)}
        invoice={{ id: invoiceId, clientId, currency: cur, balance: totals.balance, businessProfileId }}
      />

      <ConfirmDialog
        open={removing !== null}
        title="Remove payment from invoice"
        confirmLabel="Remove"
        pending={remove.isPending}
        error={remove.error ? errorMessage(remove.error) : null}
        onClose={() => setRemoving(null)}
        onConfirm={() => removing && remove.mutate({ id: removing.paymentId, allocationId: removing.allocationId })}
      >
        {removing && (
          <p>
            {formatMoney(removing.amount, cur)} goes back to the client's credit and this invoice owes it again. The
            payment itself stays on record.
          </p>
        )}
      </ConfirmDialog>
    </section>
  );
}

function Figure({
  label,
  value,
  strong,
  className = '',
}: {
  label: string;
  value: string;
  strong?: boolean;
  className?: string;
}) {
  return (
    <div className={`grid min-w-0 gap-0.5 bg-panel px-3 py-2.5 ${className}`}>
      <dt className="text-[12px] text-ink-muted">{label}</dt>
      <dd className={strong ? 'm-0 text-[18px] font-semibold tabular-nums' : 'm-0 text-[15px] tabular-nums'}>
        {value}
      </dd>
    </div>
  );
}
