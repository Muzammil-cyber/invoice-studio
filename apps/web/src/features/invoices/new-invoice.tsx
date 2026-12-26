import { ApiError, createInvoice, type Invoice } from '@invoice-studio/api-client';
import { useQueryClient } from '@tanstack/react-query';
import { Link, useNavigate } from '@tanstack/react-router';
import { ChevronLeft } from 'lucide-react';
import { type FormEvent, useEffect, useState } from 'react';
import { Button, Select } from '@/components/ui/controls';
import { FormError, FormField, TextInput } from '@/components/ui/form';
import { errorMessage } from '@/lib/api';
import { invalidateInvoices } from './autosave';
import { fieldErrors, newForm, toDraftInput } from './form-state';
import { InvoiceDesk } from './invoice-preview';
import { useClientOptions, useProfileOptions } from './pickers';

/**
 * Starting an invoice: choose who it is from and to, then the draft opens in the
 * editor. Currency, terms, notes and design come from the profile and client.
 */
export function NewInvoice({ clientId: initialClient }: { clientId?: string }) {
  const qc = useQueryClient();
  const navigate = useNavigate();
  const profiles = useProfileOptions();
  const clients = useClientOptions();
  const [profileId, setProfileId] = useState('');
  const [clientId, setClientId] = useState(initialClient ?? '');
  const [manualClient, setManualClient] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string>();
  const [errors, setErrors] = useState<Record<string, string>>({});

  // Preselect the default profile once profiles load.
  useEffect(() => {
    if (!profileId && profiles.data?.length) {
      setProfileId((profiles.data.find((p) => p.isDefault) ?? profiles.data[0])?.id ?? '');
    }
  }, [profiles.data, profileId]);
  useEffect(() => {
    if (clients.isError) setManualClient(true);
  }, [clients.isError]);

  async function create(e: FormEvent) {
    e.preventDefault();
    if (!clientId) {
      setErrors({ clientId: 'Choose who the invoice is for.' });
      return;
    }
    setBusy(true);
    setError(undefined);
    setErrors({});
    const form = newForm({ businessProfileId: profileId, clientId });
    const { input, lineKeys } = toDraftInput(form);
    try {
      const inv = (await createInvoice(input)).data as Invoice; // 201 Created
      await invalidateInvoices(qc);
      await navigate({ to: '/invoices/$invoiceId', params: { invoiceId: inv.id }, replace: true });
    } catch (err) {
      if (err instanceof ApiError && err.status === 422 && err.problem?.errors?.length) {
        setErrors(fieldErrors(err.problem, form, lineKeys));
      } else {
        setError(errorMessage(err));
      }
      setBusy(false);
    }
  }

  return (
    <div className="grid h-full min-h-0 grid-rows-[48px_minmax(0,1fr)] overflow-hidden lg:grid-cols-[minmax(420px,520px)_minmax(0,1fr)]">
      <header className="flex items-center gap-3 border-b border-line bg-chrome px-4 lg:col-span-2">
        <Link to="/invoices" className="flex items-center gap-1 text-[13px] text-ink-muted hover:text-ink">
          <ChevronLeft className="size-4" /> Invoices
        </Link>
        <h1 className="text-[14px] font-semibold">New invoice</h1>
      </header>
      <form onSubmit={create} className="grid content-start gap-5 border-r border-line bg-chrome px-5 py-6">
        <p className="text-[13px] text-ink-muted">
          Choose who the invoice is from and who it's for. The currency, payment terms, notes and design start from
          their settings, and you can change any of them in the draft.
        </p>
        <FormField
          label="From"
          error={errors.businessProfileId}
          help={
            profiles.isError
              ? 'Business profiles could not be loaded. The default profile will be used.'
              : profiles.data?.length === 0
                ? 'Add a business profile in Settings first.'
                : undefined
          }
        >
          <Select value={profileId} onChange={(e) => setProfileId(e.target.value)} disabled={!profiles.data?.length}>
            {!profiles.data?.length && <option value="">Default business profile</option>}
            {profiles.data?.map((p) => (
              <option key={p.id} value={p.id}>
                {p.name}
              </option>
            ))}
          </Select>
        </FormField>
        <FormField
          label="Billed to"
          error={errors.clientId}
          help={
            manualClient
              ? 'Clients could not be loaded. Paste the client id instead.'
              : clients.data?.length === 0
                ? 'Add a client on the Clients page first.'
                : undefined
          }
        >
          {manualClient ? (
            <TextInput
              value={clientId}
              onChange={(e) => setClientId(e.target.value.trim())}
              aria-invalid={!!errors.clientId}
            />
          ) : (
            <Select value={clientId} onChange={(e) => setClientId(e.target.value)} aria-invalid={!!errors.clientId}>
              <option value="">Choose a client</option>
              {clients.data?.map((c) => (
                <option key={c.id} value={c.id}>
                  {c.name}
                </option>
              ))}
            </Select>
          )}
        </FormField>
        <FormError>{error}</FormError>
        <div>
          <Button type="submit" variant="primary" disabled={busy}>
            {busy ? 'Creating…' : 'Create draft'}
          </Button>
        </div>
      </form>
      <div className="hidden min-h-0 overflow-y-auto lg:block">
        <InvoiceDesk empty="The invoice appears here once the draft is created." />
      </div>
    </div>
  );
}
