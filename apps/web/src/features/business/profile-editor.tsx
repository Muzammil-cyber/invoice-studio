import {
  archiveBusinessProfile,
  type BusinessProfile,
  createBusinessProfile,
  setDefaultBusinessProfile,
  unarchiveBusinessProfile,
  updateBusinessProfile,
  useExampleInvoiceNumber,
  useListCountries,
  useListCurrencies,
  useListLocales,
  useListTemplates,
} from '@invoice-studio/api-client';
import { useQueryClient } from '@tanstack/react-query';
import { Link, useNavigate } from '@tanstack/react-router';
import { Archive, ArchiveRestore, ChevronLeft, LoaderCircle, Star } from 'lucide-react';
import { type ReactNode, useMemo, useState } from 'react';
import { Button, Select } from '@/components/ui/controls';
import { FormError, FormField, FormSection, TextArea, TextInput } from '@/components/ui/form';
import { Badge } from '@/components/ui/page';
import { errorMessage, unwrap } from '@/lib/api';
import { useDebounced } from '@/lib/use-debounced';
import { invalidateBusiness } from './cache';
import {
  emptyForm,
  type FieldErrors,
  fieldErrors,
  type ProfileForm,
  toForm,
  toInput,
  unmappedErrors,
} from './form-model';
import { LogoField } from './logo-field';
import { PaymentDetailsEditor } from './payment-details-editor';
import { ReceivingAccount } from './receiving-account';

const shownFields = [
  'name',
  'legalName',
  'tagline',
  'email',
  'phone',
  'website',
  'address',
  'country',
  'taxIdLabel',
  'taxId',
  'defaultCurrency',
  'defaultPaymentTerms',
  'defaultTemplateId',
  'defaultNotes',
  'defaultFooter',
  'paymentDetails',
  'receivingAccountId',
  'invoicePrefix',
  'invoiceNumberFormat',
  'estimatePrefix',
  'estimateNumberFormat',
  'locale',
] as const;

/** Create (no profile) or edit a business profile. */
export function ProfileEditor({ profile: initial }: { profile?: BusinessProfile }) {
  const qc = useQueryClient();
  const navigate = useNavigate();
  const [profile, setProfile] = useState(initial);
  const [form, setForm] = useState<ProfileForm>(() => (initial ? toForm(initial) : emptyForm()));
  const [saved, setSaved] = useState(() => JSON.stringify(toInput(form).input));
  const [errors, setErrors] = useState<FieldErrors>({});
  const [formError, setFormError] = useState<string | null>(null);
  const [busy, setBusy] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);

  const currencies = useListCurrencies();
  const countries = useListCountries();
  const templates = useListTemplates();
  const locales = useListLocales();

  const set =
    <K extends keyof ProfileForm>(key: K) =>
    (value: ProfileForm[K]) => {
      setForm((f) => ({ ...f, [key]: value }));
      setNotice(null);
    };
  const text = (key: keyof ProfileForm) => ({
    value: form[key] as string,
    'aria-invalid': !!errors[key],
    onChange: (e: { target: { value: string } }) => set(key)(e.target.value as never),
  });

  const dirty = JSON.stringify(toInput(form).input) !== saved;

  // Live example of the next invoice number, from the server's own formatter.
  const numberParams = useDebounced(
    { format: form.invoiceNumberFormat, prefix: form.invoicePrefix, profileId: profile?.id },
    250,
  );
  const example = useExampleInvoiceNumber(numberParams);
  const exampleBody = example.data ? unwrap(example.data) : undefined;
  const estimateParams = useDebounced(
    {
      format: form.estimateNumberFormat,
      prefix: form.estimatePrefix,
      profileId: profile?.id,
      kind: 'estimate' as const,
    },
    250,
  );
  const estimateExample = useExampleInvoiceNumber(estimateParams);
  const estimateBody = estimateExample.data ? unwrap(estimateExample.data) : undefined;

  function adopt(p: BusinessProfile) {
    setProfile(p);
    void invalidateBusiness(qc);
  }

  async function save() {
    const { input, rowKeys } = toInput(form);
    setBusy('save');
    setErrors({});
    setFormError(null);
    try {
      if (profile) {
        const p = unwrap(await updateBusinessProfile(profile.id, input));
        adopt(p);
        const next = toForm(p);
        setForm(next);
        setSaved(JSON.stringify(toInput(next).input));
        setNotice('Changes saved.');
      } else {
        const p = (await createBusinessProfile(input)).data as BusinessProfile;
        void invalidateBusiness(qc);
        await navigate({ to: '/settings/business/$id', params: { id: p.id } });
      }
    } catch (err) {
      const fe = fieldErrors(err, rowKeys);
      setErrors(fe);
      const extra = unmappedErrors(fe, shownFields);
      setFormError(
        Object.keys(fe).length > 0
          ? ['Some details need fixing before this profile can be saved.', ...extra].join(' ')
          : errorMessage(err),
      );
    } finally {
      setBusy(null);
    }
  }

  async function act(name: string, fn: () => Promise<{ data: unknown }>, done: string) {
    setBusy(name);
    setFormError(null);
    try {
      adopt((await fn()).data as BusinessProfile);
      setNotice(done);
    } catch (err) {
      setFormError(errorMessage(err));
    } finally {
      setBusy(null);
    }
  }

  const currencyOptions = useMemo(() => (currencies.data ? unwrap(currencies.data) : []), [currencies.data]);
  const countryOptions = countries.data ? unwrap(countries.data) : [];
  const templateOptions = templates.data ? unwrap(templates.data) : [];
  const localeOptions = locales.data ? unwrap(locales.data) : [];

  return (
    <div className="grid gap-2">
      <Link
        to="/settings/business"
        className="inline-flex w-fit items-center gap-1 text-[12px] text-ink-muted hover:text-ink"
      >
        <ChevronLeft className="size-3.5" /> Business profiles
      </Link>
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex min-w-0 items-center gap-2">
          <h2 className="truncate text-[18px] font-semibold">
            {profile ? profile.name : form.name.trim() || 'New business profile'}
          </h2>
          {profile?.isDefault && <Badge tone="accent">Default</Badge>}
          {profile?.archivedAt && <Badge>Archived</Badge>}
        </div>
        {profile && (
          <div className="flex items-center gap-2">
            {!profile.isDefault && !profile.archivedAt && (
              <Button
                size="sm"
                disabled={busy !== null}
                onClick={() =>
                  act(
                    'default',
                    () => setDefaultBusinessProfile(profile.id),
                    'This is now your default profile. New invoices and the Design Studio use it.',
                  )
                }
              >
                <Star className="size-3.5" /> Make default
              </Button>
            )}
            {profile.archivedAt ? (
              <Button
                size="sm"
                disabled={busy !== null}
                onClick={() => act('restore', () => unarchiveBusinessProfile(profile.id), 'Profile restored.')}
              >
                <ArchiveRestore className="size-3.5" /> Restore
              </Button>
            ) : (
              <Button
                size="sm"
                variant="ghost"
                disabled={busy !== null || profile.isDefault}
                title={profile.isDefault ? 'Make another profile the default before archiving this one' : undefined}
                onClick={() =>
                  act(
                    'archive',
                    () => archiveBusinessProfile(profile.id),
                    'Profile archived. It no longer appears when you create invoices; issued invoices are unchanged.',
                  )
                }
              >
                <Archive className="size-3.5" /> Archive
              </Button>
            )}
          </div>
        )}
      </div>

      <form
        noValidate
        onSubmit={(e) => {
          e.preventDefault();
          void save();
        }}
      >
        <FormSection title="Identity" description="Printed at the top of every invoice.">
          <FormField label="Business name" error={errors.name} help="The name clients see, e.g. your trading name.">
            <TextInput {...text('name')} required maxLength={200} autoComplete="organization" />
          </FormField>
          <Row>
            <FormField label="Legal name" error={errors.legalName} help="If different from the business name.">
              <TextInput {...text('legalName')} maxLength={200} />
            </FormField>
            <FormField label="Tagline" error={errors.tagline} help="A short line under the name.">
              <TextInput {...text('tagline')} maxLength={200} placeholder="Software engineering" />
            </FormField>
          </Row>
          <Row>
            <FormField label="Email" error={errors.email}>
              <TextInput {...text('email')} type="email" maxLength={254} autoComplete="email" />
            </FormField>
            <FormField label="Phone" error={errors.phone}>
              <TextInput {...text('phone')} type="tel" maxLength={50} autoComplete="tel" />
            </FormField>
          </Row>
          <FormField label="Website" error={errors.website}>
            <TextInput {...text('website')} maxLength={200} placeholder="example.com" autoComplete="url" />
          </FormField>
        </FormSection>

        <FormSection title="Address and tax" description="Shown under your name, exactly as you write it.">
          <FormField label="Address" error={errors.address} help="One line per row.">
            <TextArea {...text('address')} rows={3} maxLength={1000} autoComplete="street-address" />
          </FormField>
          <FormField label="Country" error={errors.country} help="Printed as the last address line.">
            <Select {...text('country')}>
              <option value="">No country</option>
              {countryOptions.map((c) => (
                <option key={c.code} value={c.code}>
                  {c.name}
                </option>
              ))}
            </Select>
          </FormField>
          <Row narrow>
            <FormField label="Tax ID label" error={errors.taxIdLabel}>
              <TextInput {...text('taxIdLabel')} maxLength={30} placeholder="VAT" />
            </FormField>
            <FormField label="Tax ID" error={errors.taxId}>
              <TextInput {...text('taxId')} maxLength={60} />
            </FormField>
          </Row>
        </FormSection>

        <FormSection
          title="Logo"
          description="Transparent space around a PNG logo is trimmed automatically, so it lines up with the rest of the invoice."
        >
          <LogoField profile={profile} onSaved={adopt} />
        </FormSection>

        <FormSection title="Invoice defaults" description="Filled in on new invoices; you can change them per invoice.">
          <Row>
            <FormField label="Currency" error={errors.defaultCurrency}>
              <Select {...text('defaultCurrency')}>
                {currencyOptions.length === 0 && <option value={form.defaultCurrency}>{form.defaultCurrency}</option>}
                {currencyOptions.map((c) => (
                  <option key={c.code} value={c.code}>
                    {c.name} ({c.code})
                  </option>
                ))}
              </Select>
            </FormField>
            <FormField label="Payment terms" error={errors.defaultPaymentTerms} help="Days until an invoice is due.">
              <TextInput {...text('defaultPaymentTerms')} inputMode="numeric" className="tabular-nums" />
            </FormField>
          </Row>
          <FormField
            label="Language for dates"
            error={errors.locale}
            help="Month names in recurring invoices, e.g. {month} {year} in a line description."
          >
            <Select {...text('locale')}>
              {localeOptions.length === 0 && <option value={form.locale}>{form.locale}</option>}
              {localeOptions.map((l) => (
                <option key={l.code} value={l.code}>
                  {l.name}
                </option>
              ))}
            </Select>
          </FormField>
          <FormField label="Template" error={errors.defaultTemplateId}>
            <Select {...text('defaultTemplateId')}>
              {templateOptions.length === 0 && <option value={form.defaultTemplateId}>{form.defaultTemplateId}</option>}
              {templateOptions.map((t) => (
                <option key={t.id} value={t.id}>
                  {t.name}
                </option>
              ))}
            </Select>
          </FormField>
          <FormField label="Notes" error={errors.defaultNotes} help="E.g. thanks, or how late payments are handled.">
            <TextArea {...text('defaultNotes')} rows={3} maxLength={2000} />
          </FormField>
          <FormField label="Footer" error={errors.defaultFooter} help="Small print at the bottom of each page.">
            <TextArea {...text('defaultFooter')} rows={2} maxLength={1000} />
          </FormField>
        </FormSection>

        <FormSection
          title="Getting paid"
          description="Pick the account clients pay into. Its details are printed on invoices and payments go to it."
        >
          <ReceivingAccount
            value={form.receivingAccountId}
            onChange={set('receivingAccountId')}
            error={errors.receivingAccountId}
          >
            <PaymentDetailsEditor rows={form.paymentDetails} onChange={set('paymentDetails')} errors={errors} />
          </ReceivingAccount>
        </FormSection>

        <FormSection
          title="Numbering"
          description="Invoices get the next number when you issue them, estimates when you create them. Numbers restart each year when the format includes {year}."
        >
          <Row narrow>
            <FormField label="Prefix" error={errors.invoicePrefix}>
              <TextInput {...text('invoicePrefix')} maxLength={20} />
            </FormField>
            <FormField
              label="Format"
              error={errors.invoiceNumberFormat}
              help={
                <>
                  Use <code>{'{prefix}'}</code>, <code>{'{year}'}</code> and <code>{'{seq}'}</code>;{' '}
                  <code>{'{seq:3}'}</code> pads to 3 digits.
                </>
              }
            >
              <TextInput {...text('invoiceNumberFormat')} maxLength={60} className="font-mono" spellCheck={false} />
            </FormField>
          </Row>
          <output
            aria-live="polite"
            className="flex items-baseline gap-3 rounded-md border border-line bg-panel px-3 py-2.5"
          >
            <span className="text-[12px] text-ink-muted">Next invoice</span>
            {exampleBody?.valid ? (
              <span className="text-[15px] font-semibold tabular-nums">{exampleBody.example}</span>
            ) : exampleBody ? (
              <span className="text-[13px] text-danger">{exampleBody.message}</span>
            ) : (
              <span className="text-[13px] text-ink-muted">…</span>
            )}
          </output>
          <Row narrow>
            <FormField label="Estimate prefix" error={errors.estimatePrefix}>
              <TextInput {...text('estimatePrefix')} maxLength={20} />
            </FormField>
            <FormField
              label="Estimate format"
              error={errors.estimateNumberFormat}
              help="Estimates are numbered when you create them, separately from invoices."
            >
              <TextInput {...text('estimateNumberFormat')} maxLength={60} className="font-mono" spellCheck={false} />
            </FormField>
          </Row>
          <output
            aria-live="polite"
            data-testid="estimate-number-example"
            className="flex items-baseline gap-3 rounded-md border border-line bg-panel px-3 py-2.5"
          >
            <span className="text-[12px] text-ink-muted">Next estimate</span>
            {estimateBody?.valid ? (
              <span className="text-[15px] font-semibold tabular-nums">{estimateBody.example}</span>
            ) : estimateBody ? (
              <span className="text-[13px] text-danger">{estimateBody.message}</span>
            ) : (
              <span className="text-[13px] text-ink-muted">…</span>
            )}
          </output>
        </FormSection>

        <div className="sticky bottom-0 -mx-1 flex flex-wrap items-center gap-3 border-t border-line bg-chrome/95 px-1 py-3 backdrop-blur">
          <Button type="submit" variant="primary" disabled={busy !== null || (!!profile && !dirty)}>
            {busy === 'save' && <LoaderCircle className="size-3.5 animate-spin" />}
            {profile ? 'Save changes' : 'Create profile'}
          </Button>
          {profile && dirty && (
            <Button
              variant="ghost"
              onClick={() => {
                setForm(toForm(profile));
                setErrors({});
                setFormError(null);
              }}
            >
              Discard changes
            </Button>
          )}
          {notice && !dirty && <span className="text-[13px] text-ink-muted">{notice}</span>}
          <div className="w-full">
            <FormError>{formError}</FormError>
          </div>
        </div>
      </form>
    </div>
  );
}

function Row({ children, narrow }: { children: ReactNode; narrow?: boolean }) {
  return <div className={narrow ? 'grid gap-4 sm:grid-cols-[1fr_2fr]' : 'grid gap-4 sm:grid-cols-2'}>{children}</div>;
}
