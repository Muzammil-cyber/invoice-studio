import { type ExpectedIncome as Expected, useGetExpectedIncome } from '@invoice-studio/api-client';
import { keepPreviousData } from '@tanstack/react-query';
import { Link } from '@tanstack/react-router';
import { Table, Td, Th } from '@/components/ui/table';
import { unwrap } from '@/lib/api';
import { formatDate, formatMoney } from '@/lib/format';

/**
 * Dashboard section: what the billing schedules will invoice in the next 12
 * months. The server adds it up; shows nothing without anything to expect.
 */
export function ExpectedIncome({ convert }: { convert: boolean }) {
  const q = useGetExpectedIncome({ convert }, { query: { placeholderData: keepPreviousData } });
  const data = q.data ? (unwrap(q.data) as Expected) : undefined;
  const items = data?.items ?? [];
  const hourly = data?.hourly ?? [];
  if (!data || (items.length === 0 && hourly.length === 0)) return null;
  // One total in the reporting currency when converting; otherwise one per currency.
  const total = convert ? data.total : undefined;
  return (
    <section aria-labelledby="expected-heading" className="grid gap-3">
      <div>
        <h2 id="expected-heading" className="text-[14px] font-semibold">
          Expected income
        </h2>
        <p className="text-[12px] text-ink-muted">
          Scheduled to be invoiced up to {formatDate(data.to)}, including drafts you haven’t issued. Work you bill by
          hand isn’t counted.
        </p>
      </div>
      {items.length > 0 && (
        <div className="overflow-x-auto rounded-lg border border-line bg-panel">
          <Table aria-label="Expected income">
            <thead>
              <tr>
                <Th>Schedule</Th>
                <Th>Invoices</Th>
                <Th className="text-right">Amount</Th>
              </tr>
            </thead>
            <tbody>
              {items.map((i) => (
                <tr key={i.scheduleId}>
                  <Td>
                    <span className="font-medium">{i.name}</span>
                    <span className="ml-2 text-[12px] text-ink-muted">{i.clientName}</span>
                  </Td>
                  <Td className="text-ink-muted">
                    {i.invoices} ·{' '}
                    {i.firstDate === i.lastDate
                      ? formatDate(i.firstDate)
                      : `${formatDate(i.firstDate)} – ${formatDate(i.lastDate)}`}
                  </Td>
                  <Td className="text-right tabular-nums">{formatMoney(i.amount, i.currency)}</Td>
                </tr>
              ))}
              {total ? (
                <tr className="font-semibold">
                  <Td>Total</Td>
                  <Td />
                  <Td className="text-right tabular-nums">
                    {formatMoney(total.amount, total.currency)}
                    {!total.complete && '*'}
                  </Td>
                </tr>
              ) : (
                data.totals.map((t) => (
                  <tr key={t.currency} className="font-semibold">
                    <Td>Total {t.currency}</Td>
                    <Td />
                    <Td className="text-right tabular-nums">{formatMoney(t.amount, t.currency)}</Td>
                  </tr>
                ))
              )}
            </tbody>
          </Table>
        </div>
      )}
      {total && data.ratesUsed.length > 0 && (
        <p className="text-[12px] text-ink-muted">
          Total converted at the latest rates:{' '}
          {data.ratesUsed.map((r) => `1 ${r.base} = ${r.rate} ${r.quote} on ${formatDate(r.date)}`).join(', ')}.
        </p>
      )}
      {total && !total.complete && (
        <p className="text-[12px] text-ink-muted">
          * Leaves out {total.missingCurrencies.join(', ')}, which has no rate.{' '}
          <Link to="/settings/finance" className="text-accent hover:underline">
            Enter or refresh rates
          </Link>
          .
        </p>
      )}
      {hourly.length > 0 && (
        <p className="text-[12px] text-ink-muted">Not included, billed from the time you log: {hourly.join(', ')}.</p>
      )}
    </section>
  );
}
