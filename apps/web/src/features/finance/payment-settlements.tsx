import {
  type FinanceSettlement,
  moveFinanceSettlement,
  useListFinanceAccounts,
  useListFinancePaymentSettlements,
  voidFinanceSettlement,
} from '@invoice-studio/api-client';
import { Link } from '@tanstack/react-router';
import { useState } from 'react';
import { Button, Select } from '@/components/ui/controls';
import { Badge } from '@/components/ui/page';
import { Table, Td, Th } from '@/components/ui/table';
import { errorMessage, unwrap } from '@/lib/api';
import { formatDate, formatMoney } from '@/lib/format';
import { isNegative, isZeroAmount } from './model';
import { useRefreshFinance } from './queries';
import { SettleDialog } from './settle-dialog';
import { VoidDialog } from './void-dialog';

/** Where a payment landed: its settlements into accounts, with FX differences. */
export function PaymentSettlements({ paymentId, voided }: { paymentId: string; voided: boolean }) {
  const q = useListFinancePaymentSettlements(paymentId);
  const [settling, setSettling] = useState(false);
  const [voiding, setVoiding] = useState<string | null>(null);
  const refresh = useRefreshFinance();
  const accountsQuery = useListFinanceAccounts({ limit: 200 });
  const accounts = (accountsQuery.data ? unwrap(accountsQuery.data).items : undefined) ?? [];
  const [moveError, setMoveError] = useState<string | null>(null);
  const move = async (s: FinanceSettlement, accountId: string) => {
    setMoveError(null);
    try {
      await moveFinanceSettlement(s.id, { accountId });
      await refresh();
    } catch (err) {
      setMoveError(errorMessage(err));
    }
  };
  const data = q.data ? unwrap(q.data) : undefined;
  if (!data) return null;
  const canSettle = !voided && !isZeroAmount(data.unsettled);

  return (
    <section aria-labelledby="landed-heading" className="grid gap-3">
      <div className="flex items-baseline justify-between">
        <div>
          <h2 id="landed-heading" className="text-[14px] font-semibold">
            Where it landed
          </h2>
          <p className="text-[13px] text-ink-muted">
            {isZeroAmount(data.settled)
              ? 'Not recorded in an account yet.'
              : `${formatMoney(data.settled, data.currency)} of ${formatMoney(data.amount, data.currency)} recorded in accounts.`}
          </p>
        </div>
        {canSettle && <Button onClick={() => setSettling(true)}>Record where it landed</Button>}
      </div>
      {data.settlements.length > 0 && (
        <div className="overflow-x-auto rounded-lg border border-line bg-panel">
          <Table>
            <thead>
              <tr>
                <Th>Arrived</Th>
                <Th>Account</Th>
                <Th className="text-right">Payment part</Th>
                <Th className="text-right">Landed</Th>
                <Th className="text-right">Fee</Th>
                <Th className="text-right">Rate (market)</Th>
                <Th className="text-right">FX difference</Th>
                <Th />
              </tr>
            </thead>
            <tbody>
              {data.settlements.map((s) => (
                <tr key={s.id} className={s.voided ? 'text-ink-muted line-through' : undefined}>
                  <Td>{formatDate(s.settledOn)}</Td>
                  <Td>
                    <Link to="/accounts/$accountId" params={{ accountId: s.accountId }} className="hover:underline">
                      {s.accountName}
                    </Link>
                    {s.voided && (
                      <>
                        {' '}
                        <Badge tone="danger">Voided</Badge>
                      </>
                    )}
                  </Td>
                  <Td className="text-right tabular-nums">{formatMoney(s.paymentAmount, s.paymentCurrency)}</Td>
                  <Td className="text-right tabular-nums">{formatMoney(s.grossAmount, s.settledCurrency)}</Td>
                  <Td className="text-right tabular-nums">{formatMoney(s.fee, s.settledCurrency)}</Td>
                  <Td className="text-right tabular-nums">
                    {s.actualRate}
                    {s.paymentCurrency !== s.settledCurrency && (
                      <div className="text-[12px] text-ink-muted">
                        {s.marketRate} on {formatDate(s.marketRateDate)}
                      </div>
                    )}
                  </Td>
                  <Td className={`text-right tabular-nums ${isNegative(s.fxDifference) ? 'text-danger' : ''}`}>
                    {s.paymentCurrency === s.settledCurrency ? '—' : formatMoney(s.fxDifference, s.settledCurrency)}
                  </Td>
                  <Td className="whitespace-nowrap text-right">
                    {!s.voided && accounts.some((a) => a.id !== s.accountId && a.currency === s.settledCurrency) && (
                      <Select
                        aria-label={`Move from ${s.accountName} to another account`}
                        className="mr-2 inline-block w-auto"
                        value=""
                        onChange={(e) => e.target.value && move(s, e.target.value)}
                      >
                        <option value="">Move to…</option>
                        {accounts
                          .filter((a) => a.id !== s.accountId && a.currency === s.settledCurrency)
                          .map((a) => (
                            <option key={a.id} value={a.id}>
                              {a.name}
                            </option>
                          ))}
                      </Select>
                    )}
                    {!s.voided && (
                      <Button size="sm" variant="ghost" onClick={() => setVoiding(s.id)}>
                        Void
                      </Button>
                    )}
                  </Td>
                </tr>
              ))}
            </tbody>
          </Table>
        </div>
      )}
      {moveError && (
        <p role="alert" className="text-[13px] text-danger">
          {moveError}
        </p>
      )}
      <SettleDialog open={settling} onClose={() => setSettling(false)} paymentId={paymentId} />
      <VoidDialog
        open={voiding !== null}
        title="Void this settlement?"
        description="Its deposit, fee and FX difference are voided. The payment itself and its invoices don't change."
        confirmLabel="Void settlement"
        onVoid={async (reason) => {
          if (voiding) await voidFinanceSettlement(voiding, { reason });
          await refresh();
        }}
        onClose={() => setVoiding(null)}
      />
    </section>
  );
}
