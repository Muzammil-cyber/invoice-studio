import { useGetInvoice } from '@invoice-studio/api-client';
import { createFileRoute, Link } from '@tanstack/react-router';
import { LoaderCircle } from 'lucide-react';
import { InvoiceEditor } from '@/features/invoices/invoice-editor';
import { InvoiceView } from '@/features/invoices/invoice-view';
import { errorMessage, unwrap } from '@/lib/api';

export const Route = createFileRoute('/invoices/$invoiceId')({ component: Page });

function Page() {
  const { invoiceId } = Route.useParams();
  const q = useGetInvoice(invoiceId);
  if (q.isError) {
    return (
      <div className="grid h-full place-content-center justify-items-center gap-3 text-[13px] text-ink-muted">
        <p>{errorMessage(q.error)}</p>
        <Link to="/invoices" className="text-accent hover:underline">
          Back to invoices
        </Link>
      </div>
    );
  }
  if (!q.data) {
    return (
      <div className="grid h-full place-items-center text-ink-muted">
        <LoaderCircle aria-label="Loading invoice" className="size-5 animate-spin" />
      </div>
    );
  }
  const invoice = unwrap(q.data);
  // A fresh editor per invoice (and once the draft is issued, the read-only view).
  return invoice.status === 'draft' ? (
    <InvoiceEditor key={invoice.id} invoice={invoice} />
  ) : (
    <InvoiceView key={invoice.id} invoice={invoice} />
  );
}
