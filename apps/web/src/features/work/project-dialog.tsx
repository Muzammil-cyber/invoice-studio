import {
  createProject,
  type Project,
  type ProjectInputBillingFrequency,
  type ProjectInputStatus,
  updateProject,
} from '@invoice-studio/api-client';
import { useState } from 'react';
import { Button, Select } from '@/components/ui/controls';
import { FormError, FormField, TextArea, TextInput } from '@/components/ui/form';
import { Dialog } from '@/components/ui/page';
import { useClientOptions } from '@/features/invoices/pickers';
import { errorMessage, unwrap } from '@/lib/api';
import { CurrencySelect } from './currency-select';
import { problemFields } from './lib';
import { useInvalidateWork } from './shared';
import { BillingFrequencySelect } from './terms';

/** Creates a project, or edits one when project is given. */
export function ProjectDialog({
  open,
  onClose,
  project,
  clientId,
  onSaved,
}: {
  open: boolean;
  onClose: () => void;
  project?: Project;
  clientId?: string;
  onSaved?: (p: Project) => void;
}) {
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
      const p = project ? unwrap(await updateProject(project.id, body)) : ((await createProject(body)).data as Project);
      await invalidate();
      setErrors({});
      onSaved?.(p);
      onClose();
    } catch (err) {
      const fields = problemFields(err);
      setErrors(fields);
      setMessage(Object.keys(fields).length ? undefined : errorMessage(err));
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
          <FormField label="Payment terms (days)" error={errors.paymentTerms} help="Empty uses the client's terms.">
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
