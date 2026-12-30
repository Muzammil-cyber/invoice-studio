import {
  addContractFile,
  createContract,
  createProject,
  createRecurringSchedule,
  endRecurringSchedule,
  type Project,
  type ProjectInputBillingFrequency,
  type ProjectInputStatus,
  type RecurringSchedule,
  updateProject,
  updateRecurringSchedule,
  useListRecurringSchedules,
} from '@invoice-studio/api-client';
import { useQueryClient } from '@tanstack/react-query';
import { useState } from 'react';
import { Button, Select } from '@/components/ui/controls';
import { FormError, FormField, TextArea, TextInput } from '@/components/ui/form';
import { Dialog } from '@/components/ui/page';
import { useClientOptions } from '@/features/invoices/pickers';
import { invalidateRecurring } from '@/features/recurring/cache';
import { errorMessage, unwrap } from '@/lib/api';
import { BillingFields } from './billing-fields';
import { type BillingForm, billingForm, hasSeveralLines, liveSchedule, scheduleInput } from './billing-model';
import { CurrencySelect } from './currency-select';
import { problemFields } from './lib';
import { useInvalidateWork } from './shared';

type Props = {
  open: boolean;
  onClose: () => void;
  project?: Project;
  clientId?: string;
  onSaved?: (p: Project) => void;
};

/** Creates a project, or edits one when project is given. */
export function ProjectDialog(props: Props) {
  const { project } = props;
  // The form starts from the project's current billing, so wait for it.
  const q = useListRecurringSchedules({ client: project?.clientId }, { query: { enabled: !!project && props.open } });
  if (!project) return <ProjectForm {...props} />;
  if (!q.data) {
    return (
      <Dialog
        open={props.open}
        onClose={props.onClose}
        title="Edit project"
        footer={<Button onClick={props.onClose}>Cancel</Button>}
      >
        <p className="text-[13px] text-ink-muted">{q.isError ? errorMessage(q.error) : 'Loading…'}</p>
      </Dialog>
    );
  }
  return <ProjectForm {...props} schedule={liveSchedule(unwrap(q.data), project.id)} />;
}

function ProjectForm({
  open,
  onClose,
  project,
  clientId,
  onSaved,
  schedule,
}: Props & { schedule?: RecurringSchedule }) {
  const clients = useClientOptions();
  const invalidate = useInvalidateWork();
  const [form, setForm] = useState(() => ({
    clientId: project?.clientId ?? clientId ?? '',
    name: project?.name ?? '',
    status: (project?.status ?? 'active') as ProjectInputStatus,
    currency: project?.currency ?? '',
    hourlyRate: project?.hourlyRate ?? '',
    budget: project?.budget ?? '',
    notes: project?.notes ?? '',
    paymentTerms: project?.paymentTerms?.toString() ?? '',
    billingFrequency: project?.billingFrequency ?? '',
    startDate: project?.startDate ?? '',
    endDate: project?.endDate ?? '',
  }));
  const qc = useQueryClient();
  const [billing, setBilling] = useState<BillingForm>(() => billingForm(schedule));
  const [contractFile, setContractFile] = useState<File>();
  // Set once the project exists, so a retry after a billing error updates it.
  const [savedId, setSavedId] = useState(project?.id);
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [message, setMessage] = useState<string>();
  const [busy, setBusy] = useState(false);
  const set = (k: keyof typeof form, v: string) => setForm((f) => ({ ...f, [k]: v }));

  async function save() {
    setBusy(true);
    setMessage(undefined);
    const body = {
      clientId: form.clientId,
      name: form.name,
      status: form.status,
      currency: form.currency || undefined,
      hourlyRate: form.hourlyRate.trim() || undefined,
      budget: form.budget.trim() || undefined,
      notes: form.notes,
      paymentTerms: form.paymentTerms.trim() === '' ? undefined : Number(form.paymentTerms),
      billingFrequency: (form.billingFrequency || undefined) as ProjectInputBillingFrequency | undefined,
      startDate: form.startDate || undefined,
      endDate: form.endDate || undefined,
    };
    try {
      const p = savedId ? unwrap(await updateProject(savedId, body)) : ((await createProject(body)).data as Project);
      setSavedId(p.id);
      if (billing.mode !== 'off') {
        const input = scheduleInput(billing, p, schedule);
        if (schedule) await updateRecurringSchedule(schedule.id, input);
        else await createRecurringSchedule(input);
      } else if (schedule) {
        await endRecurringSchedule(schedule.id);
      }
      if (contractFile) {
        // The contract takes its client, project and dates from the project.
        const res = await createContract({
          clientId: p.clientId,
          projectId: p.id,
          title: `${p.name} contract`,
          startDate: body.startDate,
          endDate: body.endDate,
        });
        await addContractFile((res.data as { id: string }).id, { file: contractFile });
      }
      await Promise.all([invalidate(), invalidateRecurring(qc)]);
      setErrors({});
      onSaved?.(p);
      onClose();
    } catch (err) {
      const fields = problemFields(err);
      setErrors(fields);
      setMessage(errorMessage(err));
      await invalidate();
    } finally {
      setBusy(false);
    }
  }

  return (
    <Dialog
      open={open}
      onClose={onClose}
      title={project ? 'Edit project' : 'New project'}
      footer={
        <>
          <Button onClick={onClose}>Cancel</Button>
          <Button variant="primary" onClick={() => void save()} disabled={busy}>
            {project ? 'Save project' : 'Create project'}
          </Button>
        </>
      }
    >
      <div className="grid gap-4">
        <FormField label="Client" error={errors.clientId}>
          <Select
            value={form.clientId}
            onChange={(e) => set('clientId', e.target.value)}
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
        <FormField label="Project name" error={errors.name}>
          <TextInput value={form.name} onChange={(e) => set('name', e.target.value)} aria-invalid={!!errors.name} />
        </FormField>
        <div className="grid grid-cols-3 gap-3">
          <FormField label="Currency" error={errors.currency} help="The client's, if left empty.">
            <CurrencySelect value={form.currency} onChange={(v) => set('currency', v)} allowEmpty />
          </FormField>
          <FormField label="Hourly rate" error={errors.hourlyRate} help="Used for new time entries.">
            <TextInput
              inputMode="decimal"
              className="text-right"
              value={form.hourlyRate}
              placeholder="0.00"
              onChange={(e) => set('hourlyRate', e.target.value)}
              aria-invalid={!!errors.hourlyRate}
            />
          </FormField>
          <FormField label="Budget" error={errors.budget} help="Optional.">
            <TextInput
              inputMode="decimal"
              className="text-right"
              value={form.budget}
              onChange={(e) => set('budget', e.target.value)}
              aria-invalid={!!errors.budget}
            />
          </FormField>
        </div>
        <div className="grid grid-cols-2 gap-3">
          <FormField
            label="Payment terms (days)"
            error={errors.paymentTerms}
            help="Empty uses the client's terms. Used by this project's invoices."
          >
            <TextInput
              inputMode="numeric"
              className="text-right"
              value={form.paymentTerms}
              onChange={(e) => set('paymentTerms', e.target.value)}
              aria-invalid={!!errors.paymentTerms}
            />
          </FormField>
          <FormField label="Starts" error={errors.startDate}>
            <TextInput type="date" value={form.startDate} onChange={(e) => set('startDate', e.target.value)} />
          </FormField>
          <FormField label="Ends" error={errors.endDate}>
            <TextInput
              type="date"
              value={form.endDate}
              onChange={(e) => set('endDate', e.target.value)}
              aria-invalid={!!errors.endDate}
            />
          </FormField>
        </div>
        <BillingFields
          value={billing}
          onChange={setBilling}
          errors={errors}
          severalLines={hasSeveralLines(schedule)}
          schedule={schedule}
        />
        {!project && (
          <FormField
            label="Signed contract"
            help="Optional PDF or image. It is kept under Contracts with this project's client and dates."
          >
            <input
              type="file"
              accept="application/pdf,image/*"
              className="text-[13px]"
              onChange={(e) => setContractFile(e.target.files?.[0])}
            />
          </FormField>
        )}
        {project && (
          <FormField label="Status" error={errors.status}>
            <Select value={form.status} onChange={(e) => set('status', e.target.value)}>
              <option value="active">Active</option>
              <option value="paused">Paused</option>
              <option value="done">Done</option>
              <option value="archived">Archived (hidden from lists)</option>
            </Select>
          </FormField>
        )}
        <FormField label="Notes" help="Private, never printed." error={errors.notes}>
          <TextArea value={form.notes} onChange={(e) => set('notes', e.target.value)} rows={2} />
        </FormField>
        <FormError>{message}</FormError>
      </div>
    </Dialog>
  );
}
