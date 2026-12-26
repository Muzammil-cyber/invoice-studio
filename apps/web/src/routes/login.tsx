import { useLogin } from '@invoice-studio/api-client';
import { useQueryClient } from '@tanstack/react-query';
import { createFileRoute, useNavigate } from '@tanstack/react-router';
import { type FormEvent, useState } from 'react';
import { Button } from '@/components/ui/controls';
import { FormError, FormField, TextInput } from '@/components/ui/form';
import { AuthLayout } from '@/features/auth/auth-layout';
import { safeRedirect } from '@/features/auth/guard';
import { fieldErrors, formError } from '@/features/auth/problem';
import { setSignedIn } from '@/features/auth/session';

export const Route = createFileRoute('/login')({
  validateSearch: (search: Record<string, unknown>): { redirect?: string } =>
    typeof search.redirect === 'string' ? { redirect: search.redirect } : {},
  component: LoginPage,
});

function LoginPage() {
  const { redirect } = Route.useSearch();
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const [email, setEmail] = useState('');
  const [password, setPassword] = useState('');
  const login = useLogin({
    mutation: {
      onSuccess: async (res) => {
        if (res.status !== 200) return;
        setSignedIn(queryClient, res.data);
        await navigate({ href: safeRedirect(redirect), replace: true });
      },
    },
  });
  const errors = fieldErrors(login.error);

  function submit(e: FormEvent) {
    e.preventDefault();
    login.mutate({ data: { email, password } });
  }

  return (
    <AuthLayout title="Sign in">
      <form onSubmit={submit} className="grid gap-4" noValidate>
        <FormField label="Email" error={errors.email}>
          <TextInput
            type="email"
            name="email"
            autoComplete="username"
            required
            autoFocus
            value={email}
            onChange={(e) => setEmail(e.target.value)}
            aria-invalid={!!errors.email}
            className="h-9"
          />
        </FormField>
        <FormField label="Password" error={errors.password}>
          <TextInput
            type="password"
            name="password"
            autoComplete="current-password"
            required
            value={password}
            onChange={(e) => setPassword(e.target.value)}
            aria-invalid={!!errors.password}
            className="h-9"
          />
        </FormField>
        <FormError>{formError(login.error, ['email', 'password'])}</FormError>
        <Button type="submit" variant="primary" className="mt-1 h-9" disabled={login.isPending}>
          {login.isPending ? 'Signing in…' : 'Sign in'}
        </Button>
      </form>
    </AuthLayout>
  );
}
