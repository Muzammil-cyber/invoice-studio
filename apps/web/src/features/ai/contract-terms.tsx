import {
  type AIAppliedTerm,
  type AIApplyTermsResult,
  type AIDocumentTerms,
  type AITermField,
  type Contract,
  type Project,
  useApplyAIContractTerms,
  useListContracts,
  useReadAIContractTerms,
} from '@invoice-studio/api-client';
import { Sparkles } from 'lucide-react';
import { useState } from 'react';
import { Button, Segmented, Select } from '@/components/ui/controls';
import { FormError, FormField, TextArea, TextInput } from '@/components/ui/form';
import { Badge, Dialog } from '@/components/ui/page';
import { Table, Td, Th } from '@/components/ui/table';
import { useInvalidateWork, useProjectOptions } from '@/features/work/shared';
import { frequencyLabel, rateUnitLabel } from '@/features/work/terms';
import { unwrap } from '@/lib/api';
import { aiErrorMessage, useAIFeature } from './use-ai';

/** One proposed term and where it may be applied. */
export type TermRow = {
  key: string;
  label: string;
  field: AITermField;
  /** The contract field it fills, if any. */
  contract?: string;
  /** The project field it fills, if any. */
  project?: string;
  /** Why it can't go on a project, when project is undefined. */
  projectNote?: string;
  /** How to show the value. */
  display: string;
  /** The contract's current value, for comparison. */
  current: string;
};

const isPDF = (f: Contract['files'][number]) => f.contentType === 'application/pdf';

/**
 * The proposed terms as rows that can be applied to the contract and/or a
 * project. A rate only goes on a project when it is per hour (projects keep
 * an hourly rate); notes are added, never replace existing notes.
 */
export function applicableRows(t: AIDocumentTerms, c: Contract): TermRow[] {
  const hourly = t.rateUnit.value === 'hour' || (t.rateUnit.value === '' && c.rateUnit === 'hour');
  const rows: TermRow[] = [
    {
      key: 'rate',
      label: 'Rate',
      field: t.rateAmount.value ? t.rateAmount : t.rate,
      contract: 'rate',
      project: hourly ? 'hourlyRate' : undefined,
      projectNote: hourly ? undefined : 'Projects keep an hourly rate; this rate is not per hour.',
      display: t.rateAmount.value,
      current: c.rate ?? '',
    },
    {
      key: 'rateUnit',
      label: 'Rate per',
      field: t.rateUnit,
      contract: 'rateUnit',
      projectNote: 'Projects keep an hourly rate.',
      display: rateUnitLabel(t.rateUnit.value),
      current: rateUnitLabel(c.rateUnit),
    },
    {
      key: 'currency',
      label: 'Currency',
      field: t.currency,
      contract: 'currency',
      project: 'currency',
      display: t.currency.value,
      current: c.currency ?? '',
    },
    {
      key: 'paymentTerms',
      label: 'Payment terms',
      field: t.paymentTermsDays,
      contract: 'paymentTerms',
      project: 'paymentTerms',
      display: t.paymentTermsDays.value ? `${t.paymentTermsDays.value} days` : '',
      current: c.paymentTerms != null ? `${c.paymentTerms} days` : '',
    },
    {
      key: 'startDate',
      label: 'Start date',
      field: t.startDate,
      contract: 'startDate',
      project: 'startDate',
      display: t.startDate.value,
      current: c.startDate ?? '',
    },
    {
      key: 'endDate',
      label: 'End date',
      field: t.endDate,
      contract: 'endDate',
      project: 'endDate',
      display: t.endDate.value,
      current: c.endDate ?? '',
    },
    {
      key: 'billingFrequency',
      label: 'Billing frequency',
      field: t.billingFrequency,
      contract: 'billingFrequency',
      project: 'billingFrequency',
      display: frequencyLabel(t.billingFrequency.value),
      current: frequencyLabel(c.billingFrequency),
    },
    ...t.notes.map((n, i) => ({
      key: `note-${i}`,
      label: `Note ${i + 1}`,
      field: n,
      contract: 'notes',
      project: 'notes',
      display: n.value,
      current: '',
    })),
  ];
  return rows.filter((r) => r.field.value !== '');
}

/** The request body for the rows and targets the owner ticked. */
export function applyBody(
  rows: TermRow[],
  toContract: Record<string, boolean>,
  toProject: Record<string, boolean>,
  target: { kind: 'none' } | { kind: 'existing'; projectId: string } | { kind: 'new'; name: string },
) {
  const term = (r: TermRow, field: string): AIAppliedTerm => ({
    field,
    value: r.field.value,
    excerpt: r.field.excerpt,
  });
  const notes = (sel: Record<string, boolean>) => rows.filter((r) => r.key.startsWith('note-') && sel[r.key]);
  const join = (rs: TermRow[]): AIAppliedTerm[] =>
    rs.length === 0
      ? []
      : [
          {
            field: 'notes',
            value: rs.map((r) => r.field.value).join('\n'),
            excerpt: rs.map((r) => r.field.excerpt).join(' … '),
          },
        ];
  const contract = [
    ...rows.flatMap((r) => (r.contract && r.contract !== 'notes' && toContract[r.key] ? [term(r, r.contract)] : [])),
    ...join(notes(toContract)),
  ];
  let project: { projectId?: string; name?: string; terms: AIAppliedTerm[] } | undefined;
  if (target.kind !== 'none') {
    project = {
      ...(target.kind === 'existing' ? { projectId: target.projectId } : { name: target.name }),
      terms: [
        ...rows.flatMap((r) => (r.project && r.project !== 'notes' && toProject[r.key] ? [term(r, r.project)] : [])),
        ...join(notes(toProject)),
      ],
    };
  }
  return { contract, project, source: 'ai' as const };
}

/** "Read terms with AI" for a contract: shown only when document understanding is on. */
export function ReadTermsButton({
  contract,
  defaultProjectId,
  onApplied,
  label = 'Read terms with AI',
}: {
  contract: Contract;
  defaultProjectId?: string;
  onApplied?: (r: AIApplyTermsResult) => void;
  label?: string;
}) {
  const feature = useAIFeature('documents');
  const [open, setOpen] = useState(false);
  if (!feature.available) return null;
  return (
    <>
      <Button onClick={() => setOpen(true)}>
        <Sparkles className="size-3.5" aria-hidden /> {label}
      </Button>
      {open && (
        <ContractTermsDialog
          contract={contract}
          defaultProjectId={defaultProjectId}
          onClose={() => setOpen(false)}
          onApplied={onApplied}
        />
      )}
    </>
  );
}

/**
 * Reads a contract's terms (its attached PDF or pasted text), shows each with
 * the passage it came from, and applies only the fields the owner ticks, to
 * the contract and/or a project. Nothing is saved until "Apply".
 */
export function ContractTermsDialog({
  contract,
  defaultProjectId,
  onClose,
  onApplied,
}: {
  contract: Contract;
  defaultProjectId?: string;
  onClose: () => void;
  onApplied?: (r: AIApplyTermsResult) => void;
}) {
  const pdfs = contract.files.filter(isPDF);
  const [source, setSource] = useState<'pdf' | 'text'>(pdfs.length ? 'pdf' : 'text');
  const [fileId, setFileId] = useState(pdfs[0]?.id ?? '');
  const [text, setText] = useState('');
  const read = useReadAIContractTerms();
  const apply = useApplyAIContractTerms();
  const invalidate = useInvalidateWork();
  const projects = (useProjectOptions().data ?? []).filter((p) => p.clientId === contract.clientId);
  const result = read.data ? unwrap(read.data) : undefined;
  const rows = result ? applicableRows(result.terms, contract) : [];
  const [toContract, setToContract] = useState<Record<string, boolean>>({});
  const [toProject, setToProject] = useState<Record<string, boolean>>({});
  const initialTarget = defaultProjectId ?? contract.projectId ?? '';
  const [target, setTarget] = useState<string>(initialTarget || 'none');
  const [newName, setNewName] = useState(contract.title);
  const applied = apply.data ? unwrap(apply.data) : undefined;
  const projectTarget =
    target === 'none'
      ? ({ kind: 'none' } as const)
      : target === 'new'
        ? ({ kind: 'new', name: newName } as const)
        : ({ kind: 'existing', projectId: target } as const);
  const body = applyBody(rows, toContract, toProject, projectTarget);
  const chosen = body.contract.length + (body.project?.terms.length ?? 0);

  function doRead() {
    apply.reset();
    setToContract({});
    setToProject({});
    read.mutate(
      { id: contract.id, data: source === 'pdf' ? { fileId } : { text } },
      {
        onSuccess: (res) => {
          // Start with the contract boxes ticked for values whose passage was found word for word.
          const r = applicableRows(unwrap(res).terms, contract);
          setToContract(
            Object.fromEntries(r.filter((x) => x.contract && x.field.excerptVerified).map((x) => [x.key, true])),
          );
        },
      },
    );
  }

  function doApply() {
    apply.mutate(
      { id: contract.id, data: body },
      {
        onSuccess: async (res) => {
          await invalidate();
          onApplied?.(unwrap(res));
        },
      },
    );
  }

  return (
    <Dialog
      open
      onClose={onClose}
      title="Read contract terms"
      className="max-w-4xl"
      footer={
        <>
          <Button onClick={onClose}>{applied ? 'Close' : 'Cancel'}</Button>
          {result && !applied && (
            <Button
              variant="primary"
              onClick={doApply}
              disabled={apply.isPending || chosen === 0 || (target === 'new' && newName.trim() === '')}
            >
              {apply.isPending ? 'Applying…' : `Apply ${chosen} selected`}
            </Button>
          )}
        </>
      }
    >
      <div className="grid gap-4">
        <p className="text-[13px] text-ink-muted">
          AI proposes the terms in <strong>{contract.title}</strong>, each with the passage it came from. Tick what to
          save on the contract and on a project. Nothing changes until you apply, and every applied value is recorded in
          the audit log with its passage. Scanned documents aren't supported.
        </p>
        {!result && (
          <>
            <Segmented
              label="Read from"
              value={source}
              onChange={setSource}
              options={[
                { value: 'pdf', label: 'Attached PDF' },
                { value: 'text', label: 'Paste text' },
              ]}
            />
            {source === 'pdf' ? (
              pdfs.length === 0 ? (
                <p className="text-[13px] text-ink-muted">
                  No PDF is attached to this contract. Attach the signed PDF, or paste the text.
                </p>
              ) : (
                <FormField label="PDF to read">
                  <Select value={fileId} onChange={(e) => setFileId(e.target.value)}>
                    {pdfs.map((f) => (
                      <option key={f.id} value={f.id}>
                        {f.filename}
                      </option>
                    ))}
                  </Select>
                </FormField>
              )
            ) : (
              <FormField label="Contract text">
                <TextArea value={text} onChange={(e) => setText(e.target.value)} rows={8} maxLength={200000} />
              </FormField>
            )}
            <div>
              <Button
                variant="primary"
                onClick={doRead}
                disabled={read.isPending || (source === 'pdf' ? !fileId : text.trim().length < 20)}
              >
                {read.isPending ? 'Reading…' : 'Read terms'}
              </Button>
            </div>
          </>
        )}
        {read.isError && <FormError>{aiErrorMessage(read.error)}</FormError>}
        {result && (
          <section className="grid gap-3" aria-label="Proposed terms">
            {result.fileName && <p className="text-[12px] text-ink-muted">Read from {result.fileName}.</p>}
            {result.terms.warnings.length > 0 && (
              <ul className="grid gap-1 rounded-md bg-warn-soft px-3 py-2 text-[13px] text-warn">
                {result.terms.warnings.map((w) => (
                  <li key={w}>{w}</li>
                ))}
              </ul>
            )}
            {rows.length === 0 ? (
              <p className="text-[13px] text-ink-muted">No billing terms were found in this document.</p>
            ) : (
              <>
                <div className="grid grid-cols-2 gap-3">
                  <FormField label="Project to update">
                    <Select value={target} onChange={(e) => setTarget(e.target.value)} disabled={!!applied}>
                      <option value="none">Don't change a project</option>
                      {projects.map((p) => (
                        <option key={p.id} value={p.id}>
                          {p.name}
                        </option>
                      ))}
                      <option value="new">New project…</option>
                    </Select>
                  </FormField>
                  {target === 'new' && (
                    <FormField label="New project name">
                      <TextInput value={newName} onChange={(e) => setNewName(e.target.value)} maxLength={200} />
                    </FormField>
                  )}
                </div>
                <div className="overflow-x-auto rounded-lg border border-line">
                  <Table aria-label="Terms to apply">
                    <thead>
                      <tr>
                        <Th>Term</Th>
                        <Th>Proposed</Th>
                        <Th>From the document</Th>
                        <Th>Now on contract</Th>
                        <Th className="text-center">Contract</Th>
                        <Th className="text-center">Project</Th>
                      </tr>
                    </thead>
                    <tbody>
                      {rows.map((r) => (
                        <tr key={r.key}>
                          <Td className="whitespace-nowrap text-ink-muted">{r.label}</Td>
                          <Td className="font-medium">{r.display}</Td>
                          <Td className="max-w-72 text-[12px] text-ink-muted">
                            {r.field.excerpt && (
                              <blockquote className="border-l-2 border-line pl-2 italic">{r.field.excerpt}</blockquote>
                            )}
                            {!r.field.excerptVerified && <Badge tone="warn">Not found in the document</Badge>}
                          </Td>
                          <Td className="text-[12px] text-ink-muted">{r.current || '—'}</Td>
                          <Td className="text-center">
                            {r.contract && (
                              <input
                                type="checkbox"
                                aria-label={`Apply ${r.label} to the contract`}
                                checked={!!toContract[r.key]}
                                disabled={!!applied}
                                onChange={(e) => setToContract((s) => ({ ...s, [r.key]: e.target.checked }))}
                              />
                            )}
                          </Td>
                          <Td className="text-center">
                            {r.project ? (
                              <input
                                type="checkbox"
                                aria-label={`Apply ${r.label} to the project`}
                                checked={!!toProject[r.key]}
                                disabled={target === 'none' || !!applied}
                                onChange={(e) => setToProject((s) => ({ ...s, [r.key]: e.target.checked }))}
                              />
                            ) : (
                              <span className="text-[11px] text-ink-muted" title={r.projectNote}>
                                —
                              </span>
                            )}
                          </Td>
                        </tr>
                      ))}
                    </tbody>
                  </Table>
                </div>
                {rows.some((r) => !r.project && r.projectNote && r.key === 'rate') && (
                  <p className="text-[12px] text-ink-muted">
                    Projects keep an hourly rate, so a rate that isn't per hour is saved on the contract only.
                  </p>
                )}
              </>
            )}
            {apply.isError && <FormError>{aiErrorMessage(apply.error)}</FormError>}
            {applied && (
              <p role="status" className="rounded-md bg-accent-soft px-3 py-2 text-[13px] text-accent">
                Applied {applied.applied} {applied.applied === 1 ? 'change' : 'changes'}
                {applied.project ? ` to the contract and ${applied.project.name}` : ' to the contract'}.
              </p>
            )}
          </section>
        )}
      </div>
    </Dialog>
  );
}

/**
 * On a project page: read the terms of one of the client's contracts and
 * apply them to this project (and the contract). Hidden unless document
 * understanding is on and the client has a contract.
 */
export function ProjectContractTerms({ project }: { project: Project }) {
  const feature = useAIFeature('documents');
  const q = useListContracts({ client: project.clientId }, { query: { enabled: feature.available } });
  const contracts = (q.data ? unwrap(q.data).items : [])
    .filter((c) => !c.archivedAt)
    .sort((a, b) => Number(b.projectId === project.id) - Number(a.projectId === project.id));
  const [open, setOpen] = useState(false);
  const [picked, setPicked] = useState<Contract>();
  if (!feature.available || contracts.length === 0) return null;
  const close = () => {
    setOpen(false);
    setPicked(undefined);
  };
  const chosen = picked ?? (contracts.length === 1 ? contracts[0] : undefined);
  return (
    <>
      <Button onClick={() => setOpen(true)}>
        <Sparkles className="size-3.5" aria-hidden /> Apply contract terms
      </Button>
      {open && chosen && <ContractTermsDialog contract={chosen} defaultProjectId={project.id} onClose={close} />}
      {open && !chosen && (
        <Dialog open onClose={close} title="Choose a contract" footer={<Button onClick={close}>Cancel</Button>}>
          <ul className="grid gap-2">
            {contracts.map((c) => (
              <li key={c.id}>
                <Button className="w-full justify-start" onClick={() => setPicked(c)}>
                  {c.title}
                  {c.projectName && <span className="text-ink-muted"> · {c.projectName}</span>}
                </Button>
              </li>
            ))}
          </ul>
        </Dialog>
      )}
    </>
  );
}
