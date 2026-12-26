import { ArrowDown, ArrowUp, Plus, X } from 'lucide-react';
import { Button } from '@/components/ui/controls';
import { TextInput } from '@/components/ui/form';
import { type FieldErrors, MAX_PAYMENT_ROWS, newRow, type PaymentRow } from './form-model';

/** Pure row operations, kept separate so they are easy to test. */
export const rowOps = {
  add(rows: PaymentRow[]): PaymentRow[] {
    return rows.length >= MAX_PAYMENT_ROWS ? rows : [...rows, newRow()];
  },
  remove(rows: PaymentRow[], key: string): PaymentRow[] {
    return rows.filter((r) => r.key !== key);
  },
  move(rows: PaymentRow[], key: string, by: -1 | 1): PaymentRow[] {
    const i = rows.findIndex((r) => r.key === key);
    const j = i + by;
    if (i < 0 || j < 0 || j >= rows.length) return rows;
    const next = [...rows];
    [next[i], next[j]] = [next[j] as PaymentRow, next[i] as PaymentRow];
    return next;
  },
  edit(rows: PaymentRow[], key: string, field: 'label' | 'value', text: string): PaymentRow[] {
    return rows.map((r) => (r.key === key ? { ...r, [field]: text } : r));
  },
};

/**
 * Editable list of labelled payment lines (bank, IBAN, PayPal…), printed on
 * invoices in this order.
 */
export function PaymentDetailsEditor({
  rows,
  onChange,
  errors,
}: {
  rows: PaymentRow[];
  onChange: (rows: PaymentRow[]) => void;
  errors: FieldErrors;
}) {
  const full = rows.length >= MAX_PAYMENT_ROWS;
  return (
    <div className="grid gap-2">
      {rows.length > 0 && (
        <div className="grid grid-cols-[minmax(0,2fr)_minmax(0,3fr)_auto] gap-2 text-[12px] font-medium text-ink">
          <span>Label</span>
          <span>Value</span>
          <span className="w-[88px]" />
        </div>
      )}
      <ol className="grid gap-2">
        {rows.map((row, i) => {
          const labelError = errors[`paymentDetails.${row.key}.label`];
          const valueError = errors[`paymentDetails.${row.key}.value`];
          const n = i + 1;
          return (
            <li key={row.key} className="grid gap-1">
              <div className="grid grid-cols-[minmax(0,2fr)_minmax(0,3fr)_auto] items-center gap-2">
                <TextInput
                  aria-label={`Label, row ${n}`}
                  placeholder={i === 0 ? 'Bank' : 'Label'}
                  value={row.label}
                  maxLength={60}
                  aria-invalid={!!labelError}
                  onChange={(e) => onChange(rowOps.edit(rows, row.key, 'label', e.target.value))}
                />
                <TextInput
                  aria-label={`Value, row ${n}`}
                  placeholder={i === 0 ? 'Example Bank, account 0123 4567' : 'Value'}
                  value={row.value}
                  maxLength={300}
                  aria-invalid={!!valueError}
                  onChange={(e) => onChange(rowOps.edit(rows, row.key, 'value', e.target.value))}
                />
                <div className="flex w-[88px] items-center">
                  <Button
                    variant="ghost"
                    size="icon"
                    aria-label={`Move row ${n} up`}
                    disabled={i === 0}
                    onClick={() => onChange(rowOps.move(rows, row.key, -1))}
                  >
                    <ArrowUp className="size-3.5" />
                  </Button>
                  <Button
                    variant="ghost"
                    size="icon"
                    aria-label={`Move row ${n} down`}
                    disabled={i === rows.length - 1}
                    onClick={() => onChange(rowOps.move(rows, row.key, 1))}
                  >
                    <ArrowDown className="size-3.5" />
                  </Button>
                  <Button
                    variant="ghost"
                    size="icon"
                    aria-label={`Remove row ${n}`}
                    onClick={() => onChange(rowOps.remove(rows, row.key))}
                  >
                    <X className="size-3.5" />
                  </Button>
                </div>
              </div>
              {(labelError || valueError) && (
                <p className="text-[12px] text-danger">{[labelError, valueError].filter(Boolean).join(' ')}</p>
              )}
            </li>
          );
        })}
      </ol>
      {errors.paymentDetails && <p className="text-[12px] text-danger">{errors.paymentDetails}</p>}
      <div className="flex items-center gap-3">
        <Button size="sm" onClick={() => onChange(rowOps.add(rows))} disabled={full}>
          <Plus className="size-3.5" /> Add a line
        </Button>
        <span className="text-[12px] text-ink-muted">
          {full ? `That’s the most an invoice can show (${MAX_PAYMENT_ROWS}).` : 'Empty lines are left out.'}
        </span>
      </div>
    </div>
  );
}
