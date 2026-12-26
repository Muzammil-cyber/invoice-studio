import { createEstimate, type Estimate } from '@invoice-studio/api-client';
import { createFileRoute, Link, useNavigate } from '@tanstack/react-router';
import { ChevronLeft } from 'lucide-react';
import { type FormEvent, useState } from 'react';
import { z } from 'zod';
import { Button, Select } from '@/components/ui/controls';
import { FormError, FormField } from '@/components/ui/form';
import { useClientOptions } from '@/features/invoices/pickers';
import { problemFields } from '@/features/work/lib';
import { useInvalidateWork, useProjectOptions } from '@/features/work/shared';
import { errorMessage } from '@/lib/api';

export const Route = createFileRoute('/estimates/new')({
  validateSearch: z.object({
    client: z.string().optional().catch(undefined),
    project: z.string().optional().catch(undefined),
  }),
  component: NewEstimate,
});

/** Choose who the estimate is for; the draft then opens in the editor. */
function NewEstimate() {
  const search = Route.useSearch();
  const navigate = useNavigate();
  const clients = useClientOptions();
  const projects = useProjectOptions();
  const invalidate = useInvalidateWork();
  const [clientId, setClientId] = useState(search.client ?? '');
  const [projectId, setProjectId] = useState(search.project ?? '');
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [message, setMessage] = useState<string>();
  const [busy, setBusy] = useState(false);
  const clientProjects = (projects.data ?? []).filter((p) => p.clientId === clientId);

  async function create(e: FormEvent) {
    e.preventDefault();
    if (!clientId) {
      setErrors({ clientId: 'Choose who the estimate is for.' });
      return;
    }
    setBusy(true);
    setMessage(undefined);
    try {
      const est = (await createEstimate({ clientId, projectId: projectId || undefined, lines: [] })).data as Estimate;
      await invalidate();
      await navigate({ to: '/estimates/$estimateId', params: { estimateId: est.id }, replace: true });
    } catch (err) {
      const fields = problemFields(err);
      setErrors(fields);
      setMessage(Object.keys(fields).length ? undefined : errorMessage(err));
      setBusy(false);
    }
  }

  return (
    <div className="mx-auto grid max-w-md gap-6 px-6 py-10">
      <Link to="/estimates" className="flex items-center gap-1 text-[13px] text-ink-muted hover:text-ink">
        <ChevronLeft className="size-4" /> Estimates
      </Link>
      <h1 className="text-[22px] font-semibold">New estimate</h1>
      <form className="grid gap-4" onSubmit={create}>
        <FormField label="Prepared for" error={errors.clientId}>
          <Select
            value={clientId}
            onChange={(e) => {
              setClientId(e.target.value);
              setProjectId('');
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
        <FormField
          label="Project"
          help="Optional. The estimate then shows on the project page."
          error={errors.projectId}
        >
          <Select value={projectId} onChange={(e) => setProjectId(e.target.value)} disabled={!clientProjects.length}>
            <option value="">No project</option>
            {clientProjects.map((p) => (
              <option key={p.id} value={p.id}>
                {p.name}
              </option>
            ))}
          </Select>
        </FormField>
        <FormError>{message}</FormError>
        <div>
          <Button type="submit" variant="primary" disabled={busy}>
            Create estimate
          </Button>
        </div>
      </form>
    </div>
  );
}
