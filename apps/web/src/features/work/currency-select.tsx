import { useListCurrencies } from '@invoice-studio/api-client';
import { Select } from '@/components/ui/controls';
import { unwrap } from '@/lib/api';

/** A currency picker fed by the server's list of supported currencies. */
export function CurrencySelect({
  value,
  onChange,
  allowEmpty,
  label = 'Currency',
}: {
  value: string;
  onChange: (v: string) => void;
  allowEmpty?: boolean;
  label?: string;
}) {
  const q = useListCurrencies();
  const list = q.data ? unwrap(q.data) : [];
  return (
    <Select value={value} onChange={(e) => onChange(e.target.value)} aria-label={label}>
      {allowEmpty && <option value="">Default</option>}
      {value && !list.some((c) => c.code === value) && <option value={value}>{value}</option>}
      {list.map((c) => (
        <option key={c.code} value={c.code}>
          {c.code}
        </option>
      ))}
    </Select>
  );
}
