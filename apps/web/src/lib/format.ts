// Display formatting only. Amounts are calculated by the server (internal/money)
// and arrive as decimal strings with a currency code; never do arithmetic here.

const moneyFormats = new Map<string, Intl.NumberFormat>();

/** Formats a server amount, e.g. formatMoney("1234.5", "USD") → "$1,234.50". */
export function formatMoney(amount: string, currency: string): string {
  let f = moneyFormats.get(currency);
  if (!f) {
    f = new Intl.NumberFormat(undefined, { style: 'currency', currency, currencyDisplay: 'narrowSymbol' });
    moneyFormats.set(currency, f);
  }
  // Intl accepts decimal strings exactly (no float rounding) in modern engines.
  return f.format(amount as unknown as number);
}

const dateFormat = new Intl.DateTimeFormat(undefined, { day: 'numeric', month: 'short', year: 'numeric' });

/** Formats an ISO date (YYYY-MM-DD) without timezone shifts, e.g. "5 Jan 2027". */
export function formatDate(iso: string | null | undefined): string {
  if (!iso) return '—';
  const [y, m, d] = iso.slice(0, 10).split('-').map(Number);
  return dateFormat.format(new Date(y ?? 1970, (m ?? 1) - 1, d ?? 1));
}
