import {
  archiveFinanceAccount,
  type FinanceTransaction,
  getExportBankImportTransactionsUrl,
  getListFinanceAccountTransactionsQueryKey,
  listFinanceAccountTransactions,
  unarchiveFinanceAccount,
  undoReconTransaction,
  useGetFinanceAccount,
  voidFinanceConversion,
  voidFinanceTransaction,
  voidFinanceTransfer,
} from '@invoice-studio/api-client';
import { useInfiniteQuery } from '@tanstack/react-query';
import { Link } from '@tanstack/react-router';
import { ArrowLeft, ArrowLeftRight, Download, FileUp, ListChecks, LoaderCircle, Plus, Repeat } from 'lucide-react';
import { useState } from 'react';
import { Button, buttonVariants, Switch } from '@/components/ui/controls';
import { FormError } from '@/components/ui/form';
import { Badge, EmptyState, PageBody, PageHeader } from '@/components/ui/page';
import { Table, Td, Th } from '@/components/ui/table';
import { errorMessage, unwrap } from '@/lib/api';
import { formatDate, formatMoney } from '@/lib/format';
import { AccountDialog } from './account-dialog';
import { accountKindLabel, isNegative, transactionKindLabels } from './model';
import { ConversionDialog, TransactionDialog, TransferDialog } from './money-dialogs';
import { useRefreshFinance } from './queries';
import { SettleDialog } from './settle-dialog';
import { VoidDialog } from './void-dialog';

type Voiding = { kind: 'transaction' | 'transfer' | 'conversion'; id: string } | null;

export function AccountDetail({ accountId }: { accountId: string }) {
  const account = useGetFinanceAccount(accountId);
  const [showVoided, setShowVoided] = useState(false);
  const [dialog, setDialog] = useState<'edit' | 'tx' | 'transfer' | 'convert' | 'settle' | null>(null);
  const [voiding, setVoiding] = useState<Voiding>(null);
  const [archiveError, setArchiveError] = useState<string | null>(null);
  const refresh = useRefreshFinance();
  const params = { includeVoided: showVoided || undefined, limit: 50 };
  const pages = useInfiniteQuery({
    queryKey: [...getListFinanceAccountTransactionsQueryKey(accountId, params), 'pages'],
    initialPageParam: '',
    queryFn: async ({ pageParam, signal }) =>
      unwrap(
        await listFinanceAccountTransactions(accountId, { ...params, cursor: pageParam || undefined }, { signal }),
      ),
    getNextPageParam: (last) => last.nextCursor || undefined,
  });
  const a = account.data ? unwrap(account.data) : undefined;
  const rows = pages.data?.pages.flatMap((p) => p.items) ?? [];
  const back = (
    <Link to="/accounts" className="inline-flex items-center gap-1 text-[13px] text-ink-muted hover:text-ink">
      <ArrowLeft className="size-3.5" aria-hidden /> Money & accounts
    </Link>
  );

  if (account.isError) {
    return (
      <PageBody className="grid gap-4">
        {back}
        <FormError>{errorMessage(account.error)}</FormError>
      </PageBody>
    );
  }
  if (!a) return <PageBody>{back}</PageBody>;

  async function toggleArchive() {
    if (!a) return;
    setArchiveError(null);
    try {
      await (a.archived ? unarchiveFinanceAccount(a.id) : archiveFinanceAccount(a.id));
      await refresh();
    } catch (e) {
      setArchiveError(errorMessage(e));
    }
  }

  async function undoMatch(id: string) {
    setArchiveError(null);
    try {
      await undoReconTransaction(id);
      await refresh();
    } catch (e) {
      setArchiveError(errorMessage(e));
    }
  }

  async function doVoid(reason: string) {
    if (!voiding) return;
    const body = { reason };
    if (voiding.kind === 'transaction') await voidFinanceTransaction(voiding.id, body);
    if (voiding.kind === 'transfer') await voidFinanceTransfer(voiding.id, body);
    if (voiding.kind === 'conversion') await voidFinanceConversion(voiding.id, body);
    await refresh();
  }

  return (
    <>
      <PageHeader
        title={a.name}
        description={
          <>
            {accountKindLabel(a.kind)} · {a.currency}
            {a.institution ? ` · ${a.institution}` : ''} · opened {formatDate(a.openingDate)} with{' '}
            {formatMoney(a.openingBalance, a.currency)}
            {a.archived && (
              <>
                {' '}
                <Badge>Archived</Badge>
              </>
            )}
          </>
        }
        actions={
          <>
            <Button onClick={() => setDialog('edit')}>Edit</Button>
            <Button onClick={toggleArchive}>{a.archived ? 'Unarchive' : 'Archive'}</Button>
          </>
        }
      />
      <PageBody className="grid max-w-5xl gap-6">
        {back}
        <FormError>{archiveError}</FormError>
        <section aria-label="Balance" className="flex flex-wrap items-end justify-between gap-4">
          <div>
            <div className="text-[12px] text-ink-muted">Balance</div>
            <div
              className={`text-[28px] font-semibold tabular-nums ${isNegative(a.balance) ? 'text-danger' : ''}`}
              data-testid="account-balance"
            >
              {formatMoney(a.balance, a.currency)}
            </div>
          </div>
          {!a.archived && (
            <div className="flex flex-wrap gap-2">
              <Button variant="primary" onClick={() => setDialog('tx')}>
                <Plus className="size-3.5" aria-hidden /> Add transaction
              </Button>
              <Button onClick={() => setDialog('settle')}>Record payment deposit</Button>
              <Button onClick={() => setDialog('transfer')}>
                <ArrowLeftRight className="size-3.5" aria-hidden /> Transfer
              </Button>
              <Button onClick={() => setDialog('convert')}>
                <Repeat className="size-3.5" aria-hidden /> Convert
              </Button>
            </div>
          )}
        </section>

        <section aria-label="Bank statement" className="flex flex-wrap items-center gap-2 border-y border-line py-3">
          <span className="mr-2 text-[13px] text-ink-muted">Bank statement</span>
          {!a.archived && (
            <Link
              to="/accounts/$accountId/import"
              params={{ accountId: a.id }}
              className={buttonVariants({ variant: 'secondary', size: 'sm' })}
            >
              <FileUp className="size-3.5" aria-hidden /> Import CSV
            </Link>
          )}
          <Link
            to="/accounts/$accountId/reconcile"
            params={{ accountId: a.id }}
            className={buttonVariants({ variant: 'secondary', size: 'sm' })}
          >
            <ListChecks className="size-3.5" aria-hidden /> Reconcile
          </Link>
          <a
            href={getExportBankImportTransactionsUrl(a.id)}
            download
            className={buttonVariants({ variant: 'ghost', size: 'sm' })}
          >
            <Download className="size-3.5" aria-hidden /> Download transactions (CSV)
          </a>
        </section>

        <section aria-labelledby="tx-heading" className="grid gap-3">
          <div className="flex items-center justify-between">
            <h2 id="tx-heading" className="text-[14px] font-semibold">
              Transactions
            </h2>
            <div className="w-52">
              <Switch label="Show voided" checked={showVoided} onChange={setShowVoided} />
            </div>
          </div>
          {pages.isError && <FormError>Transactions could not be loaded: {errorMessage(pages.error)}</FormError>}
          {pages.data && rows.length === 0 ? (
            <EmptyState title="No transactions yet">
              Add money in or out, record where a client payment landed, or move money from another account.
            </EmptyState>
          ) : rows.length > 0 ? (
            <div className="overflow-x-auto rounded-lg border border-line bg-panel">
              <Table>
                <thead>
                  <tr>
                    <Th>Date</Th>
                    <Th>Description</Th>
                    <Th>Kind</Th>
                    <Th className="text-right">Amount</Th>
                    <Th className="text-right">Balance</Th>
                    <Th className="w-28" />
                  </tr>
                </thead>
                <tbody>
                  {rows.map((t) => (
                    <TransactionRow key={t.id} t={t} onVoid={setVoiding} onUndoMatch={undoMatch} />
                  ))}
                </tbody>
              </Table>
            </div>
          ) : null}
          {pages.hasNextPage && (
            <Button
              onClick={() => pages.fetchNextPage()}
              disabled={pages.isFetchingNextPage}
              className="justify-self-start"
            >
              {pages.isFetchingNextPage && <LoaderCircle className="size-3.5 animate-spin" aria-hidden />}
              Show older transactions
            </Button>
          )}
        </section>
      </PageBody>
      <AccountDialog open={dialog === 'edit'} onClose={() => setDialog(null)} account={a} />
      <TransactionDialog open={dialog === 'tx'} onClose={() => setDialog(null)} account={a} />
      <TransferDialog open={dialog === 'transfer'} onClose={() => setDialog(null)} from={a.id} />
      <ConversionDialog open={dialog === 'convert'} onClose={() => setDialog(null)} from={a.id} />
      <SettleDialog open={dialog === 'settle'} onClose={() => setDialog(null)} accountId={a.id} />
      <VoidDialog
        open={voiding !== null}
        title={voiding?.kind === 'transaction' ? 'Void this transaction?' : `Void this ${voiding?.kind}?`}
        description={
          voiding?.kind === 'transaction'
            ? 'It stays on record but no longer counts towards the balance. Fees charged on it are voided too.'
            : `All of its transactions, in both accounts, are voided together. The ${voiding?.kind} stays on record.`
        }
        confirmLabel={voiding?.kind === 'transaction' ? 'Void transaction' : `Void ${voiding?.kind}`}
        onVoid={doVoid}
        onClose={() => setVoiding(null)}
      />
    </>
  );
}

function TransactionRow({
  t,
  onVoid,
  onUndoMatch,
}: {
  t: FinanceTransaction;
  onVoid: (v: Voiding) => void;
  onUndoMatch: (id: string) => void;
}) {
  const matched = t.voided && !!t.matchedTransactionId;
  return (
    <tr
      className={
        matched ? 'text-ink-muted' : t.voided ? 'text-ink-muted line-through decoration-ink-muted/50' : undefined
      }
    >
      <Td className="whitespace-nowrap">{formatDate(t.occurredOn)}</Td>
      <Td>
        <div>{t.description || transactionKindLabels[t.kind]}</div>
        {(t.counterparty || t.category) && (
          <div className="text-[12px] text-ink-muted">{[t.counterparty, t.category].filter(Boolean).join(' · ')}</div>
        )}
      </Td>
      <Td>
        <Badge tone={t.kind === 'fee' ? 'warn' : t.kind === 'deposit' ? 'accent' : 'neutral'}>
          {transactionKindLabels[t.kind] ?? t.kind}
        </Badge>
        {t.source === 'import' && (
          <>
            {' '}
            <Badge tone="warn">Imported</Badge>
          </>
        )}
        {t.reconciled && !matched && (
          <>
            {' '}
            <Badge tone="accent">Reconciled</Badge>
          </>
        )}
        {matched ? (
          <>
            {' '}
            <Badge>Matched</Badge>
          </>
        ) : (
          t.voided && (
            <>
              {' '}
              <Badge tone="danger">Voided</Badge>
            </>
          )
        )}
      </Td>
      <Td className={`text-right tabular-nums ${isNegative(t.amount) ? '' : 'text-accent'}`}>
        {formatMoney(t.amount, t.currency)}
      </Td>
      <Td className="text-right tabular-nums">{t.balanceAfter ? formatMoney(t.balanceAfter, t.currency) : ''}</Td>
      <Td className="text-right">
        {(matched || t.reconciled) && (
          <Button size="sm" variant="ghost" onClick={() => onUndoMatch(t.id)}>
            Undo reconcile
          </Button>
        )}
        {t.voided ? null : t.editable ? (
          <Button size="sm" variant="ghost" onClick={() => onVoid({ kind: 'transaction', id: t.id })}>
            Void
          </Button>
        ) : t.transferId ? (
          <Button size="sm" variant="ghost" onClick={() => onVoid({ kind: 'transfer', id: t.transferId as string })}>
            Void transfer
          </Button>
        ) : t.conversionId ? (
          <Button
            size="sm"
            variant="ghost"
            onClick={() => onVoid({ kind: 'conversion', id: t.conversionId as string })}
          >
            Void conversion
          </Button>
        ) : t.paymentId ? (
          <Link
            to="/payments/$paymentId"
            params={{ paymentId: t.paymentId }}
            className="text-[12px] text-accent hover:underline"
          >
            Open payment
          </Link>
        ) : null}
      </Td>
    </tr>
  );
}
