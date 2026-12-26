import { useListCurrencies, useSetup } from '@invoice-studio/api-client';
import { useQueryClient } from '@tanstack/react-query';
import { createFileRoute, useNavigate } from '@tanstack/react-router';
import { type FormEvent, useState } from 'react';
import { Button, Select } from '@/components/ui/controls';
import { FormError, FormField, TextInput } from '@/components/ui/form';
import { AuthLayout } from '@/features/auth/auth-layout';
import { fieldErrors, formError } from '@/features/auth/problem';
import { setSignedIn } from '@/features/auth/session';
import { checkAccount, MIN_PASSWORD } from '@/features/auth/validate';
import { unwrap } from '@/lib/api';

export const Route = createFileRoute('/setup')({ component: SetupPage });

const accountFields = ['name', 'email', 'password'] as const;
const businessFields = ['businessName', 'defaultCurrency'] as const;

type Values = Record<(typeof accountFields)[number] | (typeof businessFields)[number], string>;

function SetupPage() {
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const [step, setStep] = useState<1 | 2>(1);
  const [values, setValues] = useState<Values>({
    name: '',
    email: '',
    password: '',
    businessName: '',
    defaultCurrency: 'USD',
  });
  const [localErrors, setLocalErrors] = useState<Record<string, string>>({});
  const currencies = useListCurrencies();
  const setup = useSetup({
    mutation: {
      onSuccess: async (res) => {
        if (res.status !== 201) return;
        setSignedIn(queryClient, res.data);
        await navigate({ to: '/', replace: true });
      },
      onError: (err) => {
        // Problems with the account details are fixed on the first step.
        if (accountFields.some((f) => f in fieldErrors(err))) setStep(1);
      },
    },
  });

  const serverErrors = fieldErrors(setup.error);
  const errors = { ...serverErrors, ...localErrors };
  const set = (field: keyof Values) => (e: { target: { value: string } }) => {
    setValues((v) => ({ ...v, [field]: e.target.value }));
    setLocalErrors(({ [field]: _, ...rest }) => rest);
    if (setup.error) setup.reset();
  };

  function next(e: FormEvent) {
    e.preventDefault();
    const errs = checkAccount(values);
    setLocalErrors(errs);
    if (Object.keys(errs).length === 0) setStep(2);
  }

  function finish(e: FormEvent) {
    e.preventDefault();
    if (!values.businessName.trim()) {
      setLocalErrors({ businessName: 'Enter your business name.' });
      return;
    }
    setup.mutate({ data: values });
  }

  const list = currencies.data ? unwrap(currencies.data) : [];

  if (step === 1) {
    return (
      <AuthLayout
        aside="Step 1 of 2"
        title="Set up Invoice Studio"
        description="Create the account you'll sign in with. You're the only one who can sign in to this install."
      >
        <form onSubmit={next} className="grid gap-4" noValidate>
          <FormField label="Your name" error={errors.name}>
            <TextInput
              name="name"
              autoComplete="name"
              autoFocus
              value={values.name}
              onChange={set('name')}
              aria-invalid={!!errors.name}
              className="h-9"
            />
          </FormField>
          <FormField label="Email" error={errors.email}>
            <TextInput
              type="email"
              name="email"
              autoComplete="username"
              value={values.email}
              onChange={set('email')}
              aria-invalid={!!errors.email}
              className="h-9"
            />
          </FormField>
          <FormField label="Password" error={errors.password} help={`At least ${MIN_PASSWORD} characters.`}>
            <TextInput
              type="password"
              name="password"
              autoComplete="new-password"
              value={values.password}
              onChange={set('password')}
              aria-invalid={!!errors.password}
              className="h-9"
            />
          </FormField>
          <Button type="submit" variant="primary" className="mt-1 h-9">
            Continue
          </Button>
        </form>
      </AuthLayout>
    );
  }

  const currency = list.find((c) => c.code === values.defaultCurrency);
  return (
    <AuthLayout
      aside="Step 2 of 2"
      title="Your business"
      description="This is the name your invoices go out under. You can add a logo, address and more in settings later."
    >
      <form onSubmit={finish} className="grid gap-4" noValidate>
        <FormField label="Business name" error={errors.businessName}>
          <TextInput
            name="businessName"
            autoComplete="organization"
            autoFocus
            value={values.businessName}
            onChange={set('businessName')}
            aria-invalid={!!errors.businessName}
            className="h-9"
          />
        </FormField>
        <FormField
          label="Default currency"
          error={errors.defaultCurrency}
          help="New invoices start in this currency. You can change it per invoice."
        >
          <Select
            name="defaultCurrency"
            value={values.defaultCurrency}
            onChange={set('defaultCurrency')}
            aria-invalid={!!errors.defaultCurrency}
            disabled={!currencies.data}
            className="h-9"
          >
            {list.length === 0 && <option value={values.defaultCurrency}>{values.defaultCurrency}</option>}
            {list.map((c) => (
              <option key={c.code} value={c.code}>
                {c.code} – {c.name}
              </option>
            ))}
          </Select>
        </FormField>

        {/* How the name will head an invoice, so the choice feels concrete. */}
        <div aria-hidden className="rounded-md border border-line bg-desk/60 px-4 py-3">
          <div className="truncate text-[15px] font-semibold">{values.businessName.trim() || 'Your business'}</div>
          <div className="mt-2 flex items-baseline justify-between border-t border-line pt-2 text-[12px] text-ink-muted">
            <span>Invoice total</span>
            <span className="tabular-nums">
              {currency?.symbol ?? ''}0.00 {values.defaultCurrency}
            </span>
          </div>
        </div>

        <FormError>
          {currencies.isError
            ? 'Could not load the list of currencies. Reload the page to try again.'
            : formError(setup.error, [...accountFields, ...businessFields])}
        </FormError>
        <div className="mt-1 flex gap-2">
          <Button type="button" className="h-9" onClick={() => setStep(1)}>
            Back
          </Button>
          <Button type="submit" variant="primary" className="h-9 flex-1" disabled={setup.isPending}>
            {setup.isPending ? 'Setting up…' : 'Finish setup'}
          </Button>
        </div>
      </form>
    </AuthLayout>
  );
}
