import { useListFinanceAccounts } from '@invoice-studio/api-client';
import { Link } from '@tanstack/react-router';
import { type ReactNode, useState } from 'react';
import { createPortal } from 'react-dom';
import { Button, Select } from '@/components/ui/controls';
import { FormField } from '@/components/ui/form';
import { AccountDialog } from '@/features/finance/account-dialog';
import { unwrap } from '@/lib/api';

/**
 * The account a business is paid into. When that account has its own payment
 * details they are what invoices print; otherwise the rows typed here
 * (`children`) are.
 */
export function ReceivingAccount({
  value,
  onChange,
  error,
  children,
}: {
  value: string;
  onChange: (id: string) => void;
  error?: string;
  children: ReactNode;
}) {
  const q = useListFinanceAccounts({ limit: 200 });
  const accounts = (q.data ? unwrap(q.data).items : undefined) ?? [];
  const [adding, setAdding] = useState(false);
  const account = accounts.find((a) => a.id === value);
  const lines = account?.paymentDetails ?? [];

  return (
    <div className="grid gap-3">
      <div className="flex items-end gap-2">
        <div className="grow">
          <FormField label="Paid into" error={error}>
            <Select value={value} onChange={(e) => onChange(e.target.value)}>
              <option value="">No account</option>
              {accounts.map((a) => (
                <option key={a.id} value={a.id}>
                  {a.name} ({a.currency})
                </option>
              ))}
            </Select>
          </FormField>
        </div>
        <Button onClick={() => setAdding(true)}>Add account</Button>
      </div>
      {account && lines.length > 0 ? (
        <div className="grid gap-2 rounded-md border border-line bg-panel px-3 py-2.5 text-[13px]">
          <dl className="m-0 grid grid-cols-[auto_1fr] gap-x-4 gap-y-1">
            {lines.map((l) => (
              <div key={`${l.label}:${l.value}`} className="contents">
                <dt className="text-ink-muted">{l.label}</dt>
                <dd className="m-0">{l.value}</dd>
              </div>
            ))}
          </dl>
          <Link to="/accounts/$accountId" params={{ accountId: account.id }} className="text-accent hover:underline">
            Change these on the account
          </Link>
        </div>
      ) : (
        <>
          {account && (
            <p className="text-[12px] text-ink-muted">
              {account.name} has no payment details yet, so invoices print the rows below. You can move them to the
              account.
            </p>
          )}
          {children}
        </>
      )}
      {/* The dialog is outside the profile form: a form can't be nested in another. */}
      {createPortal(
        <AccountDialog open={adding} onClose={() => setAdding(false)} onSaved={(a) => onChange(a.id)} />,
        document.body,
      )}
    </div>
  );
}
