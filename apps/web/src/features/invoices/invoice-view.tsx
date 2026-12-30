import {
  duplicateInvoice,
  getGetInvoiceQueryKey,
  type Invoice,
  type InvoiceVoidOutputBody,
  voidInvoice,
} from '@invoice-studio/api-client';
import { useQueryClient } from '@tanstack/react-query';
import { Link, useNavigate } from '@tanstack/react-router';
import { Ban, ChevronLeft, Copy, Download, Repeat } from 'lucide-react';
import { useState } from 'react';
import { Button } from '@/components/ui/controls';
import { FormError, FormField, TextArea } from '@/components/ui/form';
import { Dialog } from '@/components/ui/page';
import { FollowUpButton } from '@/features/ai/invoice-assistant';
import { InvoicePayments } from '@/features/payments/invoice-payments';
import { MakeRecurringDialog } from '@/features/recurring/schedule-dialogs';
import { InvoiceSourcesPanel } from '@/features/work/links';
import { errorMessage, unwrap } from '@/lib/api';
import { formatDate } from '@/lib/format';
import { invalidateInvoices } from './autosave';
import { downloadInvoicePDF } from './download';
import { Totals } from './invoice-editor';
import { InvoiceDesk } from './invoice-preview';
import { StatusBadge } from './status';

/** An issued or void invoice: read-only, with its PDF, payments and void action. */
export function InvoiceView({ invoice }: { invoice: Invoice }) {
  const qc = useQueryClient();
  const navigate = useNavigate();
  const [voiding, setVoiding] = useState(false);
  const [recurring, setRecurring] = useState(false);
  const [busy, setBusy] = useState<'pdf' | 'duplicate' | null>(null);
  const [error, setError] = useState<string>();
  const number = invoice.number ?? 'Invoice';

  async function run(kind: 'pdf' | 'duplicate', fn: () => Promise<void>) {
    setBusy(kind);
    setError(undefined);
    try {
      await fn();
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(null);
    }
  }

  const duplicate = () =>
    run('duplicate', async () => {
      const copy = (await duplicateInvoice(invoice.id)).data as Invoice; // 201 Created
      await invalidateInvoices(qc);
      await navigate({ to: '/invoices/$invoiceId', params: { invoiceId: copy.id } });
    });

  return (
    <div className="grid h-full min-h-0 grid-rows-[48px_minmax(0,1fr)] overflow-hidden lg:grid-cols-[minmax(0,1fr)_360px]">
      <header className="flex items-center gap-3 border-b border-line bg-chrome px-4 lg:col-span-2">
        <Link to="/invoices" className="flex items-center gap-1 text-[13px] text-ink-muted hover:text-ink">
          <ChevronLeft className="size-4" /> Invoices
        </Link>
        <h1 className="text-[14px] font-semibold">{number}</h1>
        <StatusBadge status={invoice.displayStatus} />
        <div className="flex-1" />
        <Button
          onClick={() => void run('pdf', () => downloadInvoicePDF(invoice.id, `${number}.pdf`))}
          disabled={busy === 'pdf'}
        >
          <Download className="size-3.5" /> {busy === 'pdf' ? 'Preparing…' : 'Download PDF'}
        </Button>
        <Button onClick={() => void duplicate()} disabled={busy === 'duplicate'}>
          <Copy className="size-3.5" /> Duplicate
        </Button>
        <Button onClick={() => setRecurring(true)}>
          <Repeat className="size-3.5" /> Make recurring
        </Button>
        {invoice.status === 'issued' && (
          <FollowUpButton invoiceId={invoice.id} paid={invoice.displayStatus === 'paid'} />
        )}
        {invoice.status === 'issued' && (
          <Button variant="ghost" onClick={() => setVoiding(true)}>
            <Ban className="size-3.5" /> Void
          </Button>
        )}
      </header>

      <div className="min-h-0 overflow-y-auto">
        <InvoiceDesk id={invoice.id} version={invoice.updatedAt} />
      </div>

      <aside className="min-h-0 min-w-0 overflow-y-auto border-l border-line bg-chrome">
        <div className="grid grid-cols-[minmax(0,1fr)] gap-6 px-5 py-5">
          <FormError>{error}</FormError>
          {invoice.status === 'void' && (
            <div className="rounded-md bg-ink/5 px-3 py-2 text-[13px]">
              <p className="font-medium">Voided {formatDate(invoice.voidedAt)}</p>
              <p className="text-ink-muted">{invoice.voidReason}</p>
            </div>
          )}
          {invoice.replacesInvoiceId && (
            <p className="text-[13px] text-ink-muted">
              Replaces a voided invoice.{' '}
              <Link
                to="/invoices/$invoiceId"
                params={{ invoiceId: invoice.replacesInvoiceId }}
                className="text-accent underline-offset-2 hover:underline"
              >
                Open the original
              </Link>
            </p>
          )}

          <dl className="grid grid-cols-[auto_1fr] gap-x-6 gap-y-1.5 text-[13px]">
            <dt className="text-ink-muted">Client</dt>
            <dd>{invoice.clientName}</dd>
            <dt className="text-ink-muted">From</dt>
            <dd>{invoice.businessName}</dd>
            <dt className="text-ink-muted">Issued</dt>
            <dd>{formatDate(invoice.issueDate)}</dd>
            <dt className="text-ink-muted">Due</dt>
            <dd>{formatDate(invoice.dueDate)}</dd>
            {invoice.reference && (
              <>
                <dt className="text-ink-muted">Reference</dt>
                <dd>{invoice.reference}</dd>
              </>
            )}
            <dt className="text-ink-muted">Currency</dt>
            <dd>{invoice.currency}</dd>
          </dl>

          <Totals invoice={invoice} />

          <InvoiceSourcesPanel invoiceId={invoice.id} />

          <InvoicePayments
            invoiceId={invoice.id}
            status={invoice.status}
            currency={invoice.currency}
            total={invoice.total}
            amountPaid={invoice.amountPaid}
            balance={invoice.balance}
            clientId={invoice.clientId}
            businessProfileId={invoice.businessProfileId}
          />
        </div>
      </aside>

      <VoidDialog open={voiding} invoice={invoice} onClose={() => setVoiding(false)} />
      {recurring && (
        <MakeRecurringDialog
          invoice={invoice}
          onClose={() => setRecurring(false)}
          onCreated={() => void navigate({ to: '/invoices/recurring' })}
        />
      )}
    </div>
  );
}

function VoidDialog({ open, invoice, onClose }: { open: boolean; invoice: Invoice; onClose: () => void }) {
  const qc = useQueryClient();
  const navigate = useNavigate();
  const [reason, setReason] = useState('');
  const [replace, setReplace] = useState(true);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string>();

  async function submit() {
    if (!reason.trim()) {
      setError('Say why the invoice is void. The reason stays on the record.');
      return;
    }
    setBusy(true);
    setError(undefined);
    try {
      const out: InvoiceVoidOutputBody = unwrap(await voidInvoice(invoice.id, { reason: reason.trim(), replace }));
      qc.setQueryData(getGetInvoiceQueryKey(invoice.id), { data: out.invoice, status: 200, headers: new Headers() });
      await invalidateInvoices(qc);
      onClose();
      if (out.replacement) {
        await navigate({ to: '/invoices/$invoiceId', params: { invoiceId: out.replacement.id } });
      }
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
      title={`Void ${invoice.number ?? 'this invoice'}?`}
      footer={
        <>
          <Button onClick={onClose}>Cancel</Button>
          <Button
            variant="primary"
            className="bg-danger hover:bg-danger/90"
            onClick={() => void submit()}
            disabled={busy}
          >
            {busy ? 'Voiding…' : 'Void invoice'}
          </Button>
        </>
      }
    >
      <div className="grid gap-4 text-[13px]">
        <p>
          A void invoice stays on record with its number, so numbering has no gaps, but the client no longer owes it.
        </p>
        <FormField label="Reason" help="For example: wrong hourly rate.">
          <TextArea value={reason} onChange={(e) => setReason(e.target.value)} rows={2} aria-invalid={!!error} />
        </FormField>
        <label className="flex items-start gap-2">
          <input
            type="checkbox"
            className="mt-0.5 accent-[var(--accent)]"
            checked={replace}
            onChange={(e) => setReplace(e.target.checked)}
          />
          <span>
            Create a corrected copy
            <span className="block text-ink-muted">
              Opens a new draft with the same details for you to fix and issue.
            </span>
          </span>
        </label>
        <FormError>{error}</FormError>
      </div>
    </Dialog>
  );
}
