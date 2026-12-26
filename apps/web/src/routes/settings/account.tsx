import { useChangePassword, useGetMe } from '@invoice-studio/api-client';
import { createFileRoute } from '@tanstack/react-router';
import { type FormEvent, useState } from 'react';
import { Button } from '@/components/ui/controls';
import { FormError, FormField, FormSection, TextInput } from '@/components/ui/form';
import { fieldErrors, formError } from '@/features/auth/problem';
import { checkNewPassword, MIN_PASSWORD } from '@/features/auth/validate';
import { unwrap } from '@/lib/api';

export const Route = createFileRoute('/settings/account')({ component: AccountSettings });

function AccountSettings() {
  const me = useGetMe();
  const owner = me.data ? unwrap(me.data) : undefined;

  return (
    <div>
      <FormSection title="Account" description="The account you sign in with.">
        <dl className="grid grid-cols-[auto_1fr] gap-x-6 gap-y-2 text-[13px]">
          <dt className="text-ink-muted">Name</dt>
          <dd>{owner?.name ?? (me.isError ? '—' : 'Loading…')}</dd>
          <dt className="text-ink-muted">Email</dt>
          <dd>{owner?.email ?? (me.isError ? '—' : 'Loading…')}</dd>
        </dl>
      </FormSection>
      <FormSection
        title="Password"
        description="Changing your password signs you out everywhere else, such as on another computer or phone."
      >
        <ChangePasswordForm />
      </FormSection>
    </div>
  );
}

const empty = { currentPassword: '', newPassword: '', confirm: '' };

function ChangePasswordForm() {
  const [values, setValues] = useState(empty);
  const [localErrors, setLocalErrors] = useState<Record<string, string>>({});
  const [done, setDone] = useState(false);
  const change = useChangePassword({
    mutation: {
      onSuccess: () => {
        setValues(empty);
        setDone(true);
      },
    },
  });
  const errors = { ...fieldErrors(change.error), ...localErrors };

  const set = (field: keyof typeof empty) => (e: { target: { value: string } }) => {
    setValues((v) => ({ ...v, [field]: e.target.value }));
    setLocalErrors(({ [field]: _, ...rest }) => rest);
    setDone(false);
    if (change.error) change.reset();
  };

  function submit(e: FormEvent) {
    e.preventDefault();
    const errs = checkNewPassword(values);
    setLocalErrors(errs);
    if (Object.keys(errs).length > 0) return;
    change.mutate({ data: { currentPassword: values.currentPassword, newPassword: values.newPassword } });
  }

  return (
    <form onSubmit={submit} className="grid gap-4" noValidate>
      {/* Lets password managers tie the new password to the right account. */}
      <input type="text" name="username" autoComplete="username" hidden readOnly />
      <FormField label="Current password" error={errors.currentPassword}>
        <TextInput
          type="password"
          name="currentPassword"
          autoComplete="current-password"
          value={values.currentPassword}
          onChange={set('currentPassword')}
          aria-invalid={!!errors.currentPassword}
        />
      </FormField>
      <FormField label="New password" error={errors.newPassword} help={`At least ${MIN_PASSWORD} characters.`}>
        <TextInput
          type="password"
          name="newPassword"
          autoComplete="new-password"
          value={values.newPassword}
          onChange={set('newPassword')}
          aria-invalid={!!errors.newPassword}
        />
      </FormField>
      <FormField label="Confirm new password" error={errors.confirm}>
        <TextInput
          type="password"
          name="confirm"
          autoComplete="new-password"
          value={values.confirm}
          onChange={set('confirm')}
          aria-invalid={!!errors.confirm}
        />
      </FormField>
      <FormError>{formError(change.error, ['currentPassword', 'newPassword'])}</FormError>
      <div className="flex items-center gap-3">
        <Button type="submit" variant="primary" disabled={change.isPending}>
          {change.isPending ? 'Changing…' : 'Change password'}
        </Button>
        {done && <output className="text-[13px] text-accent">Password changed. Other sessions were signed out.</output>}
      </div>
    </form>
  );
}
