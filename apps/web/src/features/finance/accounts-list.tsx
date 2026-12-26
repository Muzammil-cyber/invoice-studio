import { useGetFinanceSettings, useListFinanceAccounts } from '@invoice-studio/api-client';
import { Link, useNavigate } from '@tanstack/react-router';
import { ArrowLeftRight, Plus, Repeat } from 'lucide-react';
import { useState } from 'react';
import { Button, Switch } from '@/components/ui/controls';
import { FormError } from '@/components/ui/form';
import { Badge, EmptyState, PageBody, PageHeader } from '@/components/ui/page';
import { RowLink, Table, Td, Th } from '@/components/ui/table';
import { errorMessage, unwrap } from '@/lib/api';
import { formatMoney } from '@/lib/format';
import { AccountDialog } from './account-dialog';
import { accountKindLabel, isNegative } from './model';
import { ConversionDialog, TransferDialog } from './money-dialogs';
import { SettleDialog } from './settle-dialog';

export function AccountsList() {
  const navigate = useNavigate();
  const [archived, setArchived] = useState(false);
  const [dialog, setDialog] = useState<'add' | 'transfer' | 'convert' | 'settle' | null>(null);
  const list = useListFinanceAccounts({ includeArchived: archived || undefined, limit: 200 });
  const settings = useGetFinanceSettings();
  const items = list.data ? unwrap(list.data).items : undefined;
  const reporting = settings.data ? unwrap(settings.data).reportingCurrency : undefined;

  return (
    <>
      <PageHeader
        title="Money & accounts"
        description="Your bank accounts, wallets, cash and cards. Balances come from their transactions; each account keeps its own currency."
        actions={
          <>
            <Button onClick={() => setDialog('transfer')} disabled={!items?.length}>
              <ArrowLeftRight className="size-3.5" aria-hidden /> Transfer
            </Button>
            <Button onClick={() => setDialog('convert')} disabled={!items?.length}>
              <Repeat className="size-3.5" aria-hidden /> Convert currency
            </Button>
            <Button onClick={() => setDialog('settle')} disabled={!items?.length}>
              Record where a payment landed
            </Button>
            <Button variant="primary" onClick={() => setDialog('add')}>
              <Plus className="size-3.5" aria-hidden /> Add account
            </Button>
          </>
        }
      />
      <PageBody className="grid max-w-5xl gap-5">
        <div className="w-56">
          <Switch label="Show archived accounts" checked={archived} onChange={setArchived} />
        </div>
        {list.isError && <FormError>Accounts could not be loaded: {errorMessage(list.error)}</FormError>}
        {items && items.length === 0 ? (
          <EmptyState
            title="No accounts yet"
            action={
              <Button variant="primary" onClick={() => setDialog('add')}>
                <Plus className="size-3.5" aria-hidden /> Add account
              </Button>
            }
          >
            Add the accounts money lands in, such as a bank account or a wallet, to track balances, record where client
            payments arrived, and see transfers, conversions and fees.
          </EmptyState>
        ) : items ? (
          <div className="overflow-x-auto rounded-lg border border-line bg-panel">
            <Table>
              <thead>
                <tr>
                  <Th>Account</Th>
                  <Th>Type</Th>
                  <Th>Currency</Th>
                  <Th className="text-right">Transactions</Th>
                  <Th className="text-right">Balance</Th>
                </tr>
              </thead>
              <tbody>
                {items.map((a) => (
                  <RowLink
                    key={a.id}
                    onClick={() => navigate({ to: '/accounts/$accountId', params: { accountId: a.id } })}
                  >
                    <Td className="font-medium">
                      <Link to="/accounts/$accountId" params={{ accountId: a.id }} className="hover:underline">
                        {a.name}
                      </Link>
                      {a.institution && <div className="text-[12px] text-ink-muted">{a.institution}</div>}
                    </Td>
                    <Td>
                      {accountKindLabel(a.kind)} {a.archived && <Badge>Archived</Badge>}
                    </Td>
                    <Td>{a.currency}</Td>
                    <Td className="text-right tabular-nums">{a.transactionCount}</Td>
                    <Td
                      className={`text-right font-semibold tabular-nums ${isNegative(a.balance) ? 'text-danger' : ''}`}
                    >
                      {formatMoney(a.balance, a.currency)}
                    </Td>
                  </RowLink>
                ))}
              </tbody>
            </Table>
          </div>
        ) : null}
        {items && items.length > 0 && (
          <p className="text-[13px] text-ink-muted">
            Balances are shown in each account's currency. The dashboard totals them in{' '}
            {reporting ?? 'your reporting currency'}, using the conversion basis chosen in Settings → Finance.
          </p>
        )}
      </PageBody>
      <AccountDialog
        open={dialog === 'add'}
        onClose={() => setDialog(null)}
        defaultCurrency={reporting}
        onSaved={(a) => navigate({ to: '/accounts/$accountId', params: { accountId: a.id } })}
      />
      <TransferDialog open={dialog === 'transfer'} onClose={() => setDialog(null)} />
      <ConversionDialog open={dialog === 'convert'} onClose={() => setDialog(null)} />
      <SettleDialog open={dialog === 'settle'} onClose={() => setDialog(null)} />
    </>
  );
}
