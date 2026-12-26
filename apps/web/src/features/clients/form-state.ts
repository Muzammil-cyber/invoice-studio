import { ApiError, type Client, type ClientFields } from '@invoice-studio/api-client';

/** The client form's values, all as strings so inputs stay controlled. */
export type ClientFormValues = {
  name: string;
  contactName: string;
  email: string;
  phone: string;
  address: string;
  country: string;
  taxIdLabel: string;
  taxId: string;
  defaultCurrency: string;
  paymentTerms: string;
  notes: string;
};

export type ClientFieldName = keyof ClientFormValues;

export const emptyClient: ClientFormValues = {
  name: '',
  contactName: '',
  email: '',
  phone: '',
  address: '',
  country: '',
  taxIdLabel: '',
  taxId: '',
  defaultCurrency: '',
  paymentTerms: '',
  notes: '',
};

export function fromClient(c: Client): ClientFormValues {
  return {
    name: c.name,
    contactName: c.contactName,
    email: c.email,
    phone: c.phone,
    address: c.address,
    country: c.country,
    taxIdLabel: c.taxIdLabel,
    taxId: c.taxId,
    defaultCurrency: c.defaultCurrency,
    paymentTerms: c.paymentTerms == null ? '' : String(c.paymentTerms),
    notes: c.notes,
  };
}

export type Checked =
  { ok: true; body: ClientFields } | { ok: false; errors: Partial<Record<ClientFieldName, string>> };

/**
 * Builds the request body, catching what can be checked before sending. The
 * server validates everything again and its messages are shown the same way.
 */
export function toBody(v: ClientFormValues): Checked {
  const errors: Partial<Record<ClientFieldName, string>> = {};
  if (!v.name.trim()) errors.name = "Enter the client's name.";
  let paymentTerms: number | undefined;
  const terms = v.paymentTerms.trim();
  if (terms !== '') {
    const n = Number(terms);
    if (!/^\d+$/.test(terms) || n > 365) errors.paymentTerms = 'Enter a whole number of days from 0 to 365.';
    else paymentTerms = n;
  }
  if (Object.keys(errors).length > 0) return { ok: false, errors };
  return {
    ok: true,
    body: {
      name: v.name.trim(),
      contactName: v.contactName.trim(),
      email: v.email.trim(),
      phone: v.phone.trim(),
      address: v.address.trim(),
      country: v.country,
      taxIdLabel: v.taxIdLabel.trim(),
      taxId: v.taxId.trim(),
      defaultCurrency: v.defaultCurrency,
      ...(paymentTerms === undefined ? {} : { paymentTerms }),
      notes: v.notes.trim(),
    },
  };
}

/** Field messages from a 422 response, keyed by field name (location "body.email" → "email"). */
export function serverFieldErrors(err: unknown): Partial<Record<ClientFieldName, string>> {
  const out: Partial<Record<ClientFieldName, string>> = {};
  if (!(err instanceof ApiError) || err.status !== 422) return out;
  for (const e of err.problem?.errors ?? []) {
    const field = e.location?.startsWith('body.') ? e.location.slice(5) : undefined;
    if (field && field in emptyClient && e.message && !out[field as ClientFieldName]) {
      out[field as ClientFieldName] = e.message;
    }
  }
  return out;
}
