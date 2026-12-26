import { type ClientFields, useListCurrencies } from '@invoice-studio/api-client';
import { type FormEvent, type ReactNode, useMemo, useState } from 'react';
import { Select } from '@/components/ui/controls';
import { FormError, FormField, FormSection, TextArea, TextInput } from '@/components/ui/form';
import { unwrap } from '@/lib/api';
import { countryOptions } from './countries';
import { type ClientFieldName, type ClientFormValues, serverFieldErrors, toBody } from './form-state';

/**
 * The add/edit client form. onSave sends the body; a rejected promise with a 422
 * shows the server's messages next to the fields.
 */
export function ClientForm({
  initial,
  onSave,
  actions,
  formError,
}: {
  initial: ClientFormValues;
  onSave: (body: ClientFields) => Promise<unknown>;
  /** Submit and cancel buttons, rendered at the bottom. */
  actions: ReactNode;
  /** A problem that isn't about one field. */
  formError?: string;
}) {
  const [values, setValues] = useState(initial);
  const [errors, setErrors] = useState<Partial<Record<ClientFieldName, string>>>({});
  const currencies = useListCurrencies();
  const countries = useMemo(countryOptions, []);

  const set = (field: ClientFieldName) => (e: { target: { value: string } }) => {
    setValues((v) => ({ ...v, [field]: e.target.value }));
    if (errors[field]) setErrors((x) => ({ ...x, [field]: undefined }));
  };

  async function submit(e: FormEvent) {
    e.preventDefault();
    const checked = toBody(values);
    if (!checked.ok) {
      setErrors(checked.errors);
      return;
    }
    setErrors({});
    try {
      await onSave(checked.body);
    } catch (err) {
      setErrors(serverFieldErrors(err));
    }
  }

  const field = (name: ClientFieldName) => ({
    value: values[name],
    onChange: set(name),
    'aria-invalid': Boolean(errors[name]),
    name,
  });

  return (
    <form onSubmit={submit} noValidate>
      <FormSection title="Client" description="The name is printed on invoices as the party you bill.">
        <FormField label="Name" help="A company, or a person if you bill them directly." error={errors.name}>
          <TextInput {...field('name')} maxLength={200} required autoComplete="organization" />
        </FormField>
        <FormField label="Contact name" help="The person invoices are addressed to." error={errors.contactName}>
          <TextInput {...field('contactName')} maxLength={200} autoComplete="off" />
        </FormField>
        <div className="grid gap-4 sm:grid-cols-2">
          <FormField label="Email" error={errors.email}>
            <TextInput {...field('email')} type="email" maxLength={254} autoComplete="off" />
          </FormField>
          <FormField label="Phone" error={errors.phone}>
            <TextInput {...field('phone')} type="tel" maxLength={50} autoComplete="off" />
          </FormField>
        </div>
      </FormSection>

      <FormSection title="Address" description="Printed under the client's name, line by line.">
        <FormField label="Address" error={errors.address}>
          <TextArea {...field('address')} rows={4} maxLength={1000} />
        </FormField>
        <FormField label="Country" error={errors.country}>
          <Select {...field('country')}>
            <option value="">No country</option>
            {countries.map((c) => (
              <option key={c.value} value={c.value}>
                {c.label}
              </option>
            ))}
          </Select>
        </FormField>
      </FormSection>

      <FormSection
        title="Billing"
        description="Defaults for new invoices to this client. Leave them empty to use your business profile's."
      >
        <div className="grid gap-4 sm:grid-cols-[140px_1fr]">
          <FormField label="Tax ID label" help="For example VAT or GSTIN." error={errors.taxIdLabel}>
            <TextInput {...field('taxIdLabel')} maxLength={30} />
          </FormField>
          <FormField label="Tax ID" error={errors.taxId}>
            <TextInput {...field('taxId')} maxLength={60} />
          </FormField>
        </div>
        <div className="grid gap-4 sm:grid-cols-2">
          <FormField label="Currency" error={errors.defaultCurrency}>
            <Select {...field('defaultCurrency')}>
              <option value="">Business profile default</option>
              {currencies.data &&
                unwrap(currencies.data).map((c) => (
                  <option key={c.code} value={c.code}>
                    {c.code} — {c.name}
                  </option>
                ))}
            </Select>
          </FormField>
          <FormField label="Payment terms" help="Days until an invoice is due." error={errors.paymentTerms}>
            <TextInput
              {...field('paymentTerms')}
              inputMode="numeric"
              placeholder="Business profile default"
              maxLength={3}
            />
          </FormField>
        </div>
      </FormSection>

      <FormSection title="Private notes" description="Only you see these. They are never printed on invoices.">
        <FormField label="Notes" error={errors.notes}>
          <TextArea {...field('notes')} rows={4} maxLength={5000} />
        </FormField>
      </FormSection>

      <div className="grid gap-3 py-6 md:pl-[252px]">
        <FormError>{formError}</FormError>
        <div className="flex gap-2">{actions}</div>
      </div>
    </form>
  );
}
