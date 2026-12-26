import {
  confirmReconTransaction,
  createReconExpense,
  matchReconTransaction,
  type ReconItem,
  type ReconOverview,
  type ReconSuggestion,
  useGetReconOverview,
} from '@invoice-studio/api-client';
import { keepPreviousData, useQueryClient } from '@tanstack/react-query';
import { Link } from '@tanstack/react-router';
import { ArrowLeft, FileUp } from 'lucide-react';
import { useState } from 'react';
import { Button, buttonVariants } from '@/components/ui/controls';
import { FormError, FormField, TextInput } from '@/components/ui/form';
import { Badge, EmptyState, PageBody, PageHeader } from '@/components/ui/page';
import { Table, Td, Th } from '@/components/ui/table';
import { transactionKindLabels } from '@/features/finance/model';
import { useRefreshFinance } from '@/features/finance/queries';
import { todayISO } from '@/features/payments/model';
import { errorMessage, unwrap } from '@/lib/api';
import { formatDate, formatMoney } from '@/lib/format';
import { useDebounced } from '@/lib/use-debounced';

// Reconcile an account with its bank statement: confirm which imported rows are
// records already in the books, mark the rest, and compare the statement balance
// with the book balance. Suggestions are only ever applied when confirmed here.

export function Reconcile({ accountId }: { accountId: string }) {
  const [asOf, setAsOf] = useState(todayISO());
  const [statementBalance, setStatementBalance] = useState('');
  const [tolerance, setTolerance] = useState('');
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState<string | null>(null);
  const refresh = useRefreshFinance();
  const qc = useQueryClient();
  const params = {
    asOf: asOf || undefined,
    statementBalance: useDebounced(statementBalance.trim(), 400) || undefined,
    tolerance: useDebounced(tolerance.trim(), 400) || undefined,
  };
  const recon = useGetReconOverview(accountId, params, { query: { placeholderData: keepPreviousData } });
  const r = recon.data ? unwrap(recon.data) : undefined;

  async function act(key: string, fn: () => Promise<unknown>) {
    setBusy(key);
    setError(null);
    try {
      await fn();
      await Promise.all([
        refresh(),
        qc.invalidateQueries({ predicate: (q) => String(q.queryKey[0]).startsWith('/api/v1/expenses') }),
      ]);
    } catch (e) {
      setError(errorMessage(e));
    } finally {
      setBusy(null);
    }
  }

  return (
    <>
      <PageHeader
        title={r ? `Reconcile ${r.accountName}` : 'Reconcile'}
        description="Check each statement row against your records. Nothing is matched until you confirm it."
        actions={
          <>
            <Link
              to="/accounts/$accountId/import"
              params={{ accountId }}
              className={buttonVariants({ variant: 'secondary' })}
            >
              <FileUp className="size-3.5" aria-hidden /> Import statement
            </Link>
            <Link to="/accounts/$accountId" params={{ accountId }} className={buttonVariants({ variant: 'ghost' })}>
              <ArrowLeft className="size-3.5" aria-hidden /> {r?.accountName ?? 'Account'}
            </Link>
          </>
        }
      />
      <PageBody className="grid max-w-5xl gap-8">
        <div className="grid gap-4 sm:grid-cols-3">
          <FormField label="Statement date" help="Balances on this date">
            <TextInput type="date" value={asOf} onChange={(e) => setAsOf(e.target.value)} />
          </FormField>
          <FormField
            label="Statement balance"
            help={
              r?.statementBalanceSource === 'statement'
                ? 'Leave empty to use the imported balance'
                : 'From your bank statement'
            }
          >
            <TextInput
              inputMode="decimal"
              placeholder={r?.statementBalanceSource === 'statement' ? r.statementBalance : '0.00'}
              value={statementBalance}
              onChange={(e) => setStatementBalance(e.target.value)}
            />
          </FormField>
          <FormField label="Match tolerance" help="Allow amounts to differ by up to this much (fees on the way)">
            <TextInput
              inputMode="decimal"
              placeholder="0.00"
              value={tolerance}
              onChange={(e) => setTolerance(e.target.value)}
            />
          </FormField>
        </div>

        {recon.isError && <FormError>{errorMessage(recon.error)}</FormError>}
        <FormError>{error}</FormError>

        {r && (
          <>
            <Balances r={r} />
            <section aria-labelledby="unreconciled-heading" className="grid gap-3">
              <h2 id="unreconciled-heading" className="text-[14px] font-semibold">
                Not reconciled yet ({r.unreconciledCount})
              </h2>
              {r.unreconciled.length === 0 ? (
                <EmptyState title="Everything is reconciled">
                  Every transaction up to {formatDate(r.asOf)} has been checked against the statement.
                </EmptyState>
              ) : (
                <div className="overflow-x-auto rounded-lg border border-line bg-panel">
                  <Table aria-label="Transactions not reconciled">
                    <thead>
                      <tr>
                        <Th>Date</Th>
                        <Th>Description</Th>
                        <Th className="text-right">Amount</Th>
                        <Th>Match</Th>
                      </tr>
                    </thead>
                    <tbody>
                      {r.unreconciled.map((it) => (
                        <ItemRow key={it.id} it={it} busy={busy} act={act} />
                      ))}
                    </tbody>
                  </Table>
                </div>
              )}
              {r.truncated && (
                <p className="text-[12px] text-ink-muted">
                  Only the newest transactions are listed. Pick an earlier date to see older ones.
                </p>
              )}
            </section>
          </>
        )}
      </PageBody>
    </>
  );
}

function Balances({ r }: { r: ReconOverview }) {
  const sourceNote =
    r.statementBalanceSource === 'statement'
      ? `From the imported statement, ${formatDate(r.statementBalanceDate)}`
      : r.statementBalanceSource === 'entered'
        ? 'As entered'
        : 'Enter it from your statement, or import one with balances';
  return (
    <section aria-label="Balances" className="grid gap-3 sm:grid-cols-3">
      <div className="rounded-lg border border-line bg-panel p-4">
        <div className="text-[12px] text-ink-muted">Statement balance</div>
        <div className="text-[20px] font-semibold tabular-nums" data-testid="statement-balance">
          {r.statementBalance ? formatMoney(r.statementBalance, r.currency) : '—'}
        </div>
        <div className="text-[12px] text-ink-muted">{sourceNote}</div>
      </div>
      <div className="rounded-lg border border-line bg-panel p-4">
        <div className="text-[12px] text-ink-muted">Book balance</div>
        <div className="text-[20px] font-semibold tabular-nums" data-testid="book-balance">
          {formatMoney(r.bookBalance, r.currency)}
        </div>
        <div className="text-[12px] text-ink-muted">
          Reconciled so far: {formatMoney(r.reconciledBalance, r.currency)}
        </div>
      </div>
      <div className="rounded-lg border border-line bg-panel p-4">
        <div className="text-[12px] text-ink-muted">Difference</div>
        <div
          className={`text-[20px] font-semibold tabular-nums ${r.balanced ? 'text-accent' : r.difference ? 'text-danger' : ''}`}
          data-testid="recon-difference"
        >
          {r.difference ? formatMoney(r.difference, r.currency) : '—'}
        </div>
        <div className="text-[12px] text-ink-muted">
          {r.balanced
            ? 'The statement and your books agree.'
            : r.importedToReview > 0
              ? `${r.importedToReview} imported ${r.importedToReview === 1 ? 'row' : 'rows'} to review below.`
              : 'Statement − books.'}
        </div>
      </div>
    </section>
  );
}

const kindLabel: Record<string, string> = {
  settlement: 'Payment deposit',
  transfer: 'Transfer',
  conversion: 'Conversion',
  fee: 'Fee',
  expense: 'Expense',
  transaction: 'Transaction',
};

function ItemRow({
  it,
  busy,
  act,
}: {
  it: ReconItem;
  busy: string | null;
  act: (key: string, fn: () => Promise<unknown>) => Promise<void>;
}) {
  const imported = it.source === 'import';
  const match = (s: ReconSuggestion) =>
    act(`${it.id}-${s.targetId}`, () =>
      matchReconTransaction({
        importedTransactionId: it.id,
        targetType: s.targetType,
        targetId: s.targetId,
        includeFees: s.includesFees,
      }),
    );
  return (
    <tr className="align-top">
      <Td className="whitespace-nowrap">{formatDate(it.occurredOn)}</Td>
      <Td>
        <div>{it.description || transactionKindLabels[it.kind]}</div>
        <div className="flex flex-wrap gap-1 pt-0.5">
          <Badge tone={imported ? 'warn' : 'neutral'}>{imported ? 'From statement' : 'In your books'}</Badge>
          {it.reference && <span className="text-[12px] text-ink-muted">Ref {it.reference}</span>}
          {!/^-?0(\.0+)?$/.test(it.feesTotal) && (
            <span className="text-[12px] text-ink-muted">{formatMoney(it.netAmount, it.currency)} after fees</span>
          )}
        </div>
      </Td>
      <Td className="text-right tabular-nums">{formatMoney(it.amount, it.currency)}</Td>
      <Td className="min-w-72">
        <div className="grid gap-1.5">
          {it.suggestions.map((s) => (
            <div key={`${s.targetType}-${s.targetId}`} className="flex items-start justify-between gap-2 text-[12px]">
              <div>
                <div className="font-medium">
                  {kindLabel[s.kind] ?? s.kind}: {s.label}
                </div>
                <div className="text-ink-muted">
                  {formatMoney(s.amount, it.currency)}
                  {s.includesFees ? ' with fees' : ''} · {formatDate(s.date)}
                  {s.daysApart > 0 ? ` (${s.daysApart} ${s.daysApart === 1 ? 'day' : 'days'} apart)` : ''}
                  {s.referenceMatch ? ' · reference matches' : ''}
                  {!/^-?0(\.0+)?$/.test(s.difference) ? ` · differs by ${formatMoney(s.difference, it.currency)}` : ''}
                </div>
              </div>
              <Button size="sm" disabled={busy !== null} onClick={() => match(s)} aria-label={`Match with ${s.label}`}>
                Match
              </Button>
            </div>
          ))}
          {imported && it.suggestions.length === 0 && (
            <span className="text-[12px] text-ink-muted">Nothing in your books looks like this row.</span>
          )}
          <div className="flex flex-wrap gap-1.5">
            <Button
              size="sm"
              variant="ghost"
              disabled={busy !== null}
              onClick={() => act(`${it.id}-ok`, () => confirmReconTransaction(it.id))}
              title={
                imported ? 'Keep this row as its own transaction (interest, bank charges…)' : 'It is on the statement'
              }
            >
              {imported ? 'Keep as new' : 'On the statement'}
            </Button>
            {it.amount.startsWith('-') && !it.expenseId && (
              <Button
                size="sm"
                variant="ghost"
                disabled={busy !== null}
                onClick={() => act(`${it.id}-expense`, () => createReconExpense(it.id, {}))}
                title="Record an expense for this money out and link the two"
              >
                Make expense
              </Button>
            )}
          </div>
        </div>
      </Td>
    </tr>
  );
}
