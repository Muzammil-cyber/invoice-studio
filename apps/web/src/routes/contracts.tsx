import {
  addContractFile,
  archiveContract,
  type Contract,
  type ContractInputBillingFrequency,
  type ContractInputRateUnit,
  createContract,
  listContracts,
  removeContractFile,
  restoreContract,
  updateContract,
} from '@invoice-studio/api-client';
import { keepPreviousData, useInfiniteQuery } from '@tanstack/react-query';
import { createFileRoute, Link } from '@tanstack/react-router';
import { Plus } from 'lucide-react';
import { useState } from 'react';
import { z } from 'zod';
import { Button, buttonVariants, Segmented, Select } from '@/components/ui/controls';
import { FormError, FormField, TextArea, TextInput } from '@/components/ui/form';
import { Dialog, EmptyState, PageBody, PageHeader } from '@/components/ui/page';
import { Table, Td, Th } from '@/components/ui/table';
import { ReadTermsButton } from '@/features/ai/contract-terms';
import { useClientOptions } from '@/features/invoices/pickers';
import { CurrencySelect } from '@/features/work/currency-select';
import { problemFields } from '@/features/work/lib';
import {
  AttachmentList,
  ContractStateBadge,
  Loading,
  UploadButton,
  useInvalidateWork,
  useProjectOptions,
} from '@/features/work/shared';
import { BillingFrequencySelect, frequencyLabel, RateUnitSelect, rateUnitLabel } from '@/features/work/terms';
import { errorMessage, unwrap } from '@/lib/api';
import { formatDate, formatMoney } from '@/lib/format';

const shows = ['current', 'expiring', 'archived'] as const;

export const Route = createFileRoute('/contracts')({
  validateSearch: z.object({ show: z.enum(shows).optional().catch(undefined) }),
  component: ContractsPage,
});

function ContractsPage() {
  const search = Route.useSearch();
  const navigate = Route.useNavigate();
  const show = search.show ?? 'current';
  const [editing, setEditing] = useState<Contract | 'new' | null>(null);
  const list = useInfiniteQuery({
    queryKey: ['/api/v1/contracts', 'list', show],
    queryFn: async ({ pageParam, signal }) =>
      unwrap(
        await listContracts(
          { expiring: show === 'expiring' || undefined, archived: show === 'archived' || undefined, cursor: pageParam },
          { signal },
        ),
      ),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (last) => last.nextCursor || undefined,
    placeholderData: keepPreviousData,
  });
  const items = (list.data?.pages.flatMap((p) => p.items) ?? []).filter((c) =>
    show === 'archived' ? !!c.archivedAt : true,
  );

  return (
    <>
      <PageHeader
        title="Contracts"
        description="Agreements with clients, with the signed copies. Contracts ending within 30 days are flagged."
        actions={
          <Button variant="primary" onClick={() => setEditing('new')}>
            <Plus className="size-3.5" aria-hidden /> New contract
          </Button>
        }
      />
      <PageBody className="grid gap-5">
        <Segmented
          label="Show"
          value={show}
          options={[
            { value: 'current', label: 'Current' },
            { value: 'expiring', label: 'Expiring soon' },
            { value: 'archived', label: 'Archived' },
          ]}
          onChange={(v) => void navigate({ search: { show: v === 'current' ? undefined : v }, replace: true })}
        />
        {list.isError && <FormError>Contracts couldn't be loaded: {errorMessage(list.error)}</FormError>}
        {list.isPending ? (
          <Loading label="Loading contracts…" />
        ) : items.length === 0 ? (
          <EmptyState
            title={show === 'current' ? 'Keep your first contract' : 'Nothing here'}
            action={
              show === 'current' && (
                <Button variant="primary" onClick={() => setEditing('new')}>
                  New contract
                </Button>
              )
            }
          >
            Store the agreement and its dates with the client, and see which contracts are about to end.
          </EmptyState>
        ) : (
          <div className="overflow-x-auto rounded-lg border border-line bg-panel">
            <Table aria-label="Contracts">
              <thead>
                <tr>
                  <Th>Contract</Th>
                  <Th>Client</Th>
                  <Th>Dates</Th>
                  <Th>Terms</Th>
                  <Th>State</Th>
                  <Th className="text-right">Files</Th>
                </tr>
              </thead>
              <tbody>
                {items.map((c) => (
                  <tr key={c.id} className="hover:bg-ink/3">
                    <Td className="font-medium">
                      <button
                        type="button"
                        className="text-left hover:text-accent hover:underline"
                        onClick={() => setEditing(c)}
                      >
                        {c.title}
                      </button>
                      {c.projectName && <div className="text-[12px] text-ink-muted">{c.projectName}</div>}
                    </Td>
                    <Td>
                      <Link to="/clients/$clientId" params={{ clientId: c.clientId }} className="hover:underline">
                        {c.clientName}
                      </Link>
                    </Td>
                    <Td className="whitespace-nowrap">
                      {c.startDate ? formatDate(c.startDate) : 'Any time'} –{' '}
                      {c.endDate ? formatDate(c.endDate) : 'open-ended'}
                    </Td>
                    <Td className="text-[12px] text-ink-muted">
                      {[
                        c.rate && c.currency ? `${formatMoney(c.rate, c.currency)} ${rateUnitLabel(c.rateUnit)}` : '',
                        c.paymentTerms != null ? `${c.paymentTerms} days to pay` : '',
                        c.billingFrequency ? frequencyLabel(c.billingFrequency) : '',
                      ]
                        .filter(Boolean)
                        .join(' · ') || '—'}
                    </Td>
                    <Td>
                      <ContractStateBadge state={c.state} />
                      {c.state === 'expiring' && c.daysLeft !== null && (
                        <span className="ml-2 text-[12px] text-ink-muted">
                          {c.daysLeft === 0 ? 'ends today' : `${c.daysLeft} days left`}
                        </span>
                      )}
                    </Td>
                    <Td className="text-right tabular-nums">{c.files.length || '—'}</Td>
                  </tr>
                ))}
              </tbody>
            </Table>
          </div>
        )}
        {list.hasNextPage && (
          <div>
            <button
              type="button"
              className={buttonVariants()}
              onClick={() => list.fetchNextPage()}
              disabled={list.isFetchingNextPage}
            >
              {list.isFetchingNextPage ? 'Loading…' : 'Load more'}
            </button>
          </div>
        )}
      </PageBody>
      {editing && (
        <ContractDialog contract={editing === 'new' ? undefined : editing} onClose={() => setEditing(null)} />
      )}
    </>
  );
}

function ContractDialog({ contract: initial, onClose }: { contract?: Contract; onClose: () => void }) {
  const clients = useClientOptions();
  const projects = useProjectOptions();
  const invalidate = useInvalidateWork();
  const [contract, setContract] = useState(initial);
  const [form, setForm] = useState(() => contractForm(initial));
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [message, setMessage] = useState<string>();
  const [busy, setBusy] = useState(false);
  const set = (k: keyof typeof form, v: string) => setForm((f) => ({ ...f, [k]: v }));
  const clientProjects = (projects.data ?? []).filter((p) => p.clientId === form.clientId);

  async function run(fn: () => Promise<{ data: unknown }>, close: boolean) {
    setBusy(true);
    setMessage(undefined);
    try {
      const res = await fn();
      setContract(res.data as Contract);
      setErrors({});
      await invalidate();
      if (close) onClose();
    } catch (err) {
      const fields = problemFields(err);
      setErrors(fields);
      setMessage(Object.keys(fields).length ? undefined : errorMessage(err));
    } finally {
      setBusy(false);
    }
  }

  const body = () => ({
    title: form.title,
    clientId: form.clientId,
    projectId: form.projectId || undefined,
    startDate: form.startDate || undefined,
    endDate: form.endDate || undefined,
    notes: form.notes,
    rate: form.rate.trim() || undefined,
    rateUnit: (form.rateUnit || undefined) as ContractInputRateUnit | undefined,
    currency: form.currency || undefined,
    paymentTerms: form.paymentTerms.trim() === '' ? undefined : Number(form.paymentTerms),
    billingFrequency: (form.billingFrequency || undefined) as ContractInputBillingFrequency | undefined,
  });

  return (
    <Dialog
      open
      onClose={onClose}
      title={contract ? contract.title : 'New contract'}
      footer={
        <>
          {contract && (
            <Button
              variant="ghost"
              disabled={busy}
              onClick={() =>
                void run(
                  () => (contract.archivedAt ? restoreContract(contract.id) : archiveContract(contract.id)),
                  true,
                )
              }
            >
              {contract.archivedAt ? 'Restore contract' : 'Archive contract'}
            </Button>
          )}
          <Button onClick={onClose}>Cancel</Button>
          <Button
            variant="primary"
            disabled={busy}
            onClick={() =>
              void run(() => (contract ? updateContract(contract.id, body()) : createContract(body())), !!contract)
            }
          >
            {contract ? 'Save contract' : 'Create contract'}
          </Button>
        </>
      }
    >
      <div className="grid gap-4">
        <FormField label="Title" error={errors.title}>
          <TextInput
            value={form.title}
            placeholder="Design retainer 2027"
            onChange={(e) => set('title', e.target.value)}
            aria-invalid={!!errors.title}
          />
        </FormField>
        <div className="grid grid-cols-2 gap-3">
          <FormField label="Client" error={errors.clientId}>
            <Select
              value={form.clientId}
              onChange={(e) => {
                set('clientId', e.target.value);
                set('projectId', '');
              }}
              aria-invalid={!!errors.clientId}
            >
              <option value="">Choose a client</option>
              {(clients.data ?? []).map((c) => (
                <option key={c.id} value={c.id}>
                  {c.name}
                </option>
              ))}
            </Select>
          </FormField>
          <FormField label="Project" help="Optional." error={errors.projectId}>
            <Select value={form.projectId} onChange={(e) => set('projectId', e.target.value)}>
              <option value="">No project</option>
              {clientProjects.map((p) => (
                <option key={p.id} value={p.id}>
                  {p.name}
                </option>
              ))}
            </Select>
          </FormField>
          <FormField label="Starts" error={errors.startDate}>
            <TextInput type="date" value={form.startDate} onChange={(e) => set('startDate', e.target.value)} />
          </FormField>
          <FormField label="Ends" help="Leave empty if open-ended." error={errors.endDate}>
            <TextInput
              type="date"
              value={form.endDate}
              onChange={(e) => set('endDate', e.target.value)}
              aria-invalid={!!errors.endDate}
            />
          </FormField>
        </div>
        {form.projectId ? (
          <p className="text-[13px] text-ink-muted">
            Rate, currency, payment terms and billing come from the project, so there is nothing to type again here.
          </p>
        ) : (
          <fieldset className="grid gap-3">
            <legend className="mb-1 text-[13px] font-medium">Agreed terms</legend>
            <div className="grid grid-cols-3 gap-3">
              <FormField label="Rate" error={errors.rate}>
                <TextInput
                  inputMode="decimal"
                  className="text-right"
                  value={form.rate}
                  placeholder="0.00"
                  onChange={(e) => set('rate', e.target.value)}
                  aria-invalid={!!errors.rate}
                />
              </FormField>
              <FormField label="Rate per" error={errors.rateUnit}>
                <RateUnitSelect value={form.rateUnit} onChange={(v) => set('rateUnit', v)} />
              </FormField>
              <FormField label="Currency" error={errors.currency}>
                <CurrencySelect value={form.currency} onChange={(v) => set('currency', v)} allowEmpty />
              </FormField>
              <FormField label="Payment terms (days)" error={errors.paymentTerms}>
                <TextInput
                  inputMode="numeric"
                  className="text-right"
                  value={form.paymentTerms}
                  onChange={(e) => set('paymentTerms', e.target.value)}
                  aria-invalid={!!errors.paymentTerms}
                />
              </FormField>
              <FormField label="Billing frequency" error={errors.billingFrequency}>
                <BillingFrequencySelect value={form.billingFrequency} onChange={(v) => set('billingFrequency', v)} />
              </FormField>
            </div>
          </fieldset>
        )}
        <FormField label="Notes" help="Private, never printed." error={errors.notes}>
          <TextArea value={form.notes} onChange={(e) => set('notes', e.target.value)} rows={2} />
        </FormField>
        {contract && !contract.archivedAt && (
          <div className="flex items-center gap-3">
            <ReadTermsButton
              contract={contract}
              onApplied={(r) => {
                setContract(r.contract);
                setForm(contractForm(r.contract));
              }}
            />
            <span className="text-[12px] text-ink-muted">
              Propose these terms from the attached PDF or pasted text, then choose what to save.
            </span>
          </div>
        )}
        {contract ? (
          <div className="grid gap-2">
            <h3 className="text-[13px] font-medium">Files</h3>
            <AttachmentList
              label="Contract files"
              files={contract.files}
              onRemove={(fileId) => void run(() => removeContractFile(contract.id, fileId), false)}
            />
            <UploadButton
              label="Attach file"
              upload={async (file) => {
                const res = await addContractFile(contract.id, { file });
                setContract(res.data as Contract);
                await invalidate();
              }}
            />
          </div>
        ) : (
          <p className="text-[12px] text-ink-muted">You can attach the signed copy once the contract is created.</p>
        )}
        <FormError>{message}</FormError>
      </div>
    </Dialog>
  );
}

function contractForm(c?: Contract) {
  return {
    title: c?.title ?? '',
    clientId: c?.clientId ?? '',
    projectId: c?.projectId ?? '',
    startDate: c?.startDate ?? '',
    endDate: c?.endDate ?? '',
    notes: c?.notes ?? '',
    rate: c?.rate ?? '',
    rateUnit: c?.rateUnit ?? '',
    currency: c?.currency ?? '',
    paymentTerms: c?.paymentTerms?.toString() ?? '',
    billingFrequency: c?.billingFrequency ?? '',
  };
}
