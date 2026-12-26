import { createInvoice, type Invoice, usePrepareAIUsualInvoice } from '@invoice-studio/api-client';
import { useQueryClient } from '@tanstack/react-query';
import { useNavigate } from '@tanstack/react-router';
import { Repeat } from 'lucide-react';
import { useState } from 'react';
import { Button } from '@/components/ui/controls';
import { FormError } from '@/components/ui/form';
import { Dialog } from '@/components/ui/page';
import { Table, Td, Th } from '@/components/ui/table';
import { invalidateInvoices } from '@/features/invoices/autosave';
import { errorMessage, unwrap } from '@/lib/api';
import { formatDate, formatMoney } from '@/lib/format';
import { aiErrorMessage, useAIFeature } from './use-ai';

/**
 * "Prepare usual invoice" on a client page. The server copies the lines,
 * rates, currency, taxes and terms of the client's last issued invoice; AI
 * only moves periods in the wording forward. Nothing is saved until the owner
 * clicks "Create draft".
 */
export function UsualInvoiceButton({ clientId }: { clientId: string }) {
  const feature = useAIFeature('invoice_writing');
  const [open, setOpen] = useState(false);
  const [creating, setCreating] = useState(false);
  const [createError, setCreateError] = useState<string>();
  const prepare = usePrepareAIUsualInvoice();
  const proposal = prepare.data ? unwrap(prepare.data) : undefined;
  const navigate = useNavigate();
  const qc = useQueryClient();
  if (!feature.available) return null;

  async function create() {
    if (!proposal) return;
    setCreating(true);
    setCreateError(undefined);
    try {
      const inv = (
        await createInvoice({
          clientId: proposal.clientId,
          businessProfileId: proposal.businessProfileId,
          currency: proposal.currency,
          issueDate: proposal.issueDate,
          dueDate: proposal.dueDate,
          templateId: proposal.templateId || undefined,
          reference: proposal.reference,
          discount: proposal.discount,
          taxes: proposal.taxes,
          lines: proposal.lines,
        })
      ).data as Invoice; // 201 Created
      await invalidateInvoices(qc);
      await navigate({ to: '/invoices/$invoiceId', params: { invoiceId: inv.id } });
    } catch (err) {
      setCreateError(errorMessage(err));
    } finally {
      setCreating(false);
    }
  }

  return (
    <>
      <Button
        onClick={() => {
          setOpen(true);
          prepare.mutate({ id: clientId });
        }}
      >
        <Repeat className="size-3.5" aria-hidden /> Prepare usual invoice
      </Button>
      <Dialog
        open={open}
        onClose={() => setOpen(false)}
        title="Prepare usual invoice"
        className="max-w-3xl"
        footer={
          <>
            <Button onClick={() => setOpen(false)}>Cancel</Button>
            <Button variant="primary" disabled={!proposal || creating} onClick={() => void create()}>
              {creating ? 'Creating…' : 'Create draft'}
            </Button>
          </>
        }
      >
        <div className="grid gap-3 text-[13px]">
          {prepare.isPending && <p className="text-ink-muted">Preparing…</p>}
          {prepare.isError && <FormError>{aiErrorMessage(prepare.error)}</FormError>}
          {proposal && (
            <>
              <p className="text-ink-muted">
                Based on invoice {proposal.basedOn[0]?.number} from {formatDate(proposal.basedOn[0]?.issueDate)}. Lines,
                rates, currency, taxes and payment terms are copied as they were; only the wording below was updated.
                Check it, then create the draft. You can still edit it before issuing.
              </p>
              <dl className="grid grid-cols-[auto_1fr] gap-x-6 gap-y-1">
                <dt className="text-ink-muted">Issue date</dt>
                <dd>{formatDate(proposal.issueDate)}</dd>
                <dt className="text-ink-muted">Due date</dt>
                <dd>
                  {formatDate(proposal.dueDate)} ({proposal.paymentTermsDays} days)
                </dd>
                <dt className="text-ink-muted">Currency</dt>
                <dd>{proposal.currency}</dd>
              </dl>
              <Table>
                <thead>
                  <tr>
                    <Th>Description</Th>
                    <Th className="text-right">Quantity</Th>
                    <Th className="text-right">Rate</Th>
                  </tr>
                </thead>
                <tbody>
                  {proposal.lines.map((l, i) => (
                    // biome-ignore lint/suspicious/noArrayIndexKey: one row per line, in order
                    <tr key={i}>
                      <Td>
                        {l.description}
                        {l.details && <div className="text-[12px] whitespace-pre-line text-ink-muted">{l.details}</div>}
                      </Td>
                      <Td className="text-right tabular-nums">
                        {l.quantity} {l.unit}
                      </Td>
                      <Td className="text-right tabular-nums">{formatMoney(l.unitPrice, proposal.currency)}</Td>
                    </tr>
                  ))}
                </tbody>
              </Table>
              {proposal.changes.length > 0 ? (
                <div>
                  <h3 className="text-[12px] font-semibold">Wording changes</h3>
                  <ul className="mt-1 grid list-disc gap-0.5 pl-5 text-ink-muted">
                    {proposal.changes.map((c) => (
                      <li key={c}>{c}</li>
                    ))}
                  </ul>
                </div>
              ) : (
                <p className="text-ink-muted">No wording needed to change.</p>
              )}
              {proposal.taxes.length > 0 && (
                <p className="text-ink-muted">Taxes: {proposal.taxes.map((t) => `${t.name} ${t.rate}%`).join(', ')}</p>
              )}
            </>
          )}
          {createError && <FormError>The draft wasn't created: {createError}</FormError>}
        </div>
      </Dialog>
    </>
  );
}
