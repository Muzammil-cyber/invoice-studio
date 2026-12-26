import type { ClientBalance } from '@invoice-studio/api-client';
import { formatMoney } from '@/lib/format';

/** Amounts per currency from the server, one per line. Shows an em dash when there are none. */
export function Balances({ amounts, className }: { amounts: ClientBalance[]; className?: string }) {
  if (amounts.length === 0) return <span className="text-ink-muted">—</span>;
  return (
    <span className={className ?? 'grid justify-items-end tabular-nums'}>
      {amounts.map((a) => (
        <span key={a.currency}>{formatMoney(a.amount, a.currency)}</span>
      ))}
    </span>
  );
}
