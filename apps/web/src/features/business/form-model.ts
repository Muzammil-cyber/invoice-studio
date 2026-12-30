import { ApiError, type BusinessProfile, type BusinessProfileInput } from '@invoice-studio/api-client';

/** One editable payment detail row. `key` keeps React rows (and errors) stable while rows move. */
export type PaymentRow = { key: string; label: string; value: string };

/** The business profile form's state: every field as the user typed it. */
export type ProfileForm = {
  name: string;
  legalName: string;
  tagline: string;
  email: string;
  phone: string;
  website: string;
  address: string;
  country: string;
  taxIdLabel: string;
  taxId: string;
  defaultCurrency: string;
  defaultPaymentTerms: string;
  defaultTemplateId: string;
  defaultNotes: string;
  defaultFooter: string;
  paymentDetails: PaymentRow[];
  receivingAccountId: string;
  invoicePrefix: string;
  invoiceNumberFormat: string;
  estimatePrefix: string;
  estimateNumberFormat: string;
  locale: string;
};

export const MAX_PAYMENT_ROWS = 12;
export const DEFAULT_NUMBER_FORMAT = '{prefix}-{year}-{seq:3}';
export const DEFAULT_ESTIMATE_PREFIX = 'EST';
export const DEFAULT_LOCALE = 'en';

let nextKey = 0;
export function newRow(label = '', value = ''): PaymentRow {
  nextKey += 1;
  return { key: `row-${nextKey}`, label, value };
}

/** A blank form for a new profile. */
export function emptyForm(): ProfileForm {
  return {
    name: '',
    legalName: '',
    tagline: '',
    email: '',
    phone: '',
    website: '',
    address: '',
    country: '',
    taxIdLabel: '',
    taxId: '',
    defaultCurrency: 'USD',
    defaultPaymentTerms: '14',
    defaultTemplateId: 'grid',
    defaultNotes: '',
    defaultFooter: '',
    paymentDetails: [newRow()],
    receivingAccountId: '',
    invoicePrefix: 'INV',
    invoiceNumberFormat: DEFAULT_NUMBER_FORMAT,
    estimatePrefix: DEFAULT_ESTIMATE_PREFIX,
    estimateNumberFormat: DEFAULT_NUMBER_FORMAT,
    locale: DEFAULT_LOCALE,
  };
}

/** Fills the form from a saved profile. */
export function toForm(p: BusinessProfile): ProfileForm {
  return {
    name: p.name,
    legalName: p.legalName ?? '',
    tagline: p.tagline ?? '',
    email: p.email ?? '',
    phone: p.phone ?? '',
    website: p.website ?? '',
    address: p.address ?? '',
    country: p.country ?? '',
    taxIdLabel: p.taxIdLabel ?? '',
    taxId: p.taxId ?? '',
    defaultCurrency: p.defaultCurrency,
    defaultPaymentTerms: String(p.defaultPaymentTerms),
    defaultTemplateId: p.defaultTemplateId,
    defaultNotes: p.defaultNotes ?? '',
    defaultFooter: p.defaultFooter ?? '',
    paymentDetails: p.paymentDetails.map((d) => newRow(d.label, d.value)),
    receivingAccountId: p.receivingAccountId ?? '',
    invoicePrefix: p.invoicePrefix,
    invoiceNumberFormat: p.invoiceNumberFormat,
    estimatePrefix: p.estimatePrefix ?? DEFAULT_ESTIMATE_PREFIX,
    estimateNumberFormat: p.estimateNumberFormat ?? DEFAULT_NUMBER_FORMAT,
    locale: p.locale ?? DEFAULT_LOCALE,
  };
}

/**
 * Builds the API request from the form. Completely empty payment rows are
 * dropped; `rowKeys[i]` is the form row sent as `paymentDetails[i]`, so server
 * errors can be shown on the right row.
 */
export function toInput(f: ProfileForm): { input: BusinessProfileInput; rowKeys: string[] } {
  const rows = f.paymentDetails.filter((r) => r.label.trim() !== '' || r.value.trim() !== '');
  const terms = f.defaultPaymentTerms.trim();
  return {
    input: {
      name: f.name.trim(),
      legalName: f.legalName.trim(),
      tagline: f.tagline.trim(),
      email: f.email.trim(),
      phone: f.phone.trim(),
      website: f.website.trim(),
      address: f.address,
      country: f.country,
      taxIdLabel: f.taxIdLabel.trim(),
      taxId: f.taxId.trim(),
      defaultCurrency: f.defaultCurrency,
      // Not a whole number: send -1 so the server explains the allowed range.
      defaultPaymentTerms: /^\d+$/.test(terms) ? Number(terms) : -1,
      defaultTemplateId: f.defaultTemplateId,
      defaultNotes: f.defaultNotes,
      defaultFooter: f.defaultFooter,
      paymentDetails: rows.map((r) => ({ label: r.label.trim(), value: r.value.trim() })),
      receivingAccountId: f.receivingAccountId || undefined,
      invoicePrefix: f.invoicePrefix.trim(),
      invoiceNumberFormat: f.invoiceNumberFormat.trim(),
      estimatePrefix: f.estimatePrefix.trim(),
      estimateNumberFormat: f.estimateNumberFormat.trim(),
      locale: f.locale,
    },
    rowKeys: rows.map((r) => r.key),
  };
}

/** Field errors keyed by form field ("email") or payment row ("paymentDetails.<rowKey>.label"). */
export type FieldErrors = Record<string, string>;

/**
 * Maps problem-details errors (`errors[].location` like `body.email` or
 * `body.paymentDetails[2].value`) to form fields.
 */
export function fieldErrors(err: unknown, rowKeys: string[]): FieldErrors {
  const out: FieldErrors = {};
  if (!(err instanceof ApiError)) return out;
  for (const e of err.problem?.errors ?? []) {
    const loc = e.location?.replace(/^body\.?/, '') ?? '';
    const message = friendly(loc, e.message ?? 'Check this value.');
    const row = /^paymentDetails\[(\d+)\]\.(label|value)$/.exec(loc);
    let field = loc;
    if (row) {
      const key = rowKeys[Number(row[1])];
      field = key ? `paymentDetails.${key}.${row[2]}` : 'paymentDetails';
    } else if (loc.startsWith('paymentDetails')) {
      field = 'paymentDetails';
    }
    if (field && !out[field]) out[field] = message;
  }
  return out;
}

// Schema errors from the API are technical ("expected number <= 365"); say it plainly.
function friendly(loc: string, message: string): string {
  if (loc === 'defaultPaymentTerms' && !/days/.test(message)) return 'Enter a number of days from 0 to 365.';
  if (loc === 'name' && /^expected length >=/.test(message)) return 'Enter the business name to print on invoices.';
  if (/^expected length >= 1$/.test(message)) return 'This can’t be empty.';
  if (/^expected length <= \d+/.test(message)) {
    const n = /(\d+)/.exec(message)?.[1];
    return `Use at most ${n} characters.`;
  }
  if (loc === 'paymentDetails' && /expected array length/.test(message)) {
    return `Use at most ${MAX_PAYMENT_ROWS} payment detail rows.`;
  }
  return message;
}

/** Problems with fields the form doesn't show, e.g. a server-side rule we don't map. */
export function unmappedErrors(errors: FieldErrors, shown: readonly string[]): string[] {
  return Object.entries(errors)
    .filter(([k]) => !shown.includes(k) && !k.startsWith('paymentDetails.'))
    .map(([, v]) => v);
}
