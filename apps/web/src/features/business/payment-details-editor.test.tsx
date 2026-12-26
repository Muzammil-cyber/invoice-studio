import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { useState } from 'react';
import { afterEach, describe, expect, it } from 'vitest';
import { MAX_PAYMENT_ROWS, newRow, type PaymentRow } from './form-model';
import { PaymentDetailsEditor, rowOps } from './payment-details-editor';

afterEach(cleanup);

describe('rowOps', () => {
  const rows = [newRow('A', '1'), newRow('B', '2'), newRow('C', '3')];
  const labels = (rs: PaymentRow[]) => rs.map((r) => r.label).join('');

  it('moves rows within bounds', () => {
    expect(labels(rowOps.move(rows, rows[2]?.key ?? '', -1))).toBe('ACB');
    expect(labels(rowOps.move(rows, rows[0]?.key ?? '', 1))).toBe('BAC');
    expect(rowOps.move(rows, rows[0]?.key ?? '', -1)).toBe(rows);
    expect(rowOps.move(rows, rows[2]?.key ?? '', 1)).toBe(rows);
  });

  it('adds up to the limit, edits and removes', () => {
    let rs: PaymentRow[] = [];
    for (let i = 0; i < MAX_PAYMENT_ROWS + 3; i++) rs = rowOps.add(rs);
    expect(rs).toHaveLength(MAX_PAYMENT_ROWS);
    expect(new Set(rs.map((r) => r.key)).size).toBe(MAX_PAYMENT_ROWS);
    expect(labels(rowOps.edit(rows, rows[1]?.key ?? '', 'label', 'X'))).toBe('AXC');
    expect(labels(rowOps.remove(rows, rows[1]?.key ?? ''))).toBe('AC');
  });
});

function Harness({ initial, errors = {} }: { initial: PaymentRow[]; errors?: Record<string, string> }) {
  const [rows, setRows] = useState(initial);
  return <PaymentDetailsEditor rows={rows} onChange={setRows} errors={errors} />;
}

describe('PaymentDetailsEditor', () => {
  it('edits, reorders, removes and adds rows', () => {
    render(<Harness initial={[newRow('Bank', 'Example Bank'), newRow('IBAN', 'DE00')]} />);
    const value = (n: number) => (screen.getByLabelText(`Label, row ${n}`) as HTMLInputElement).value;

    fireEvent.change(screen.getByLabelText('Value, row 1'), { target: { value: 'HBL' } });
    expect((screen.getByLabelText('Value, row 1') as HTMLInputElement).value).toBe('HBL');

    expect((screen.getByLabelText('Move row 1 up') as HTMLButtonElement).disabled).toBe(true);
    fireEvent.click(screen.getByLabelText('Move row 2 up'));
    expect([value(1), value(2)]).toEqual(['IBAN', 'Bank']);
    // The moved row keeps what was typed into it.
    expect((screen.getByLabelText('Value, row 2') as HTMLInputElement).value).toBe('HBL');

    fireEvent.click(screen.getByLabelText('Remove row 1'));
    expect(value(1)).toBe('Bank');
    expect(screen.queryByLabelText('Label, row 2')).toBeNull();

    fireEvent.click(screen.getByText('Add a line'));
    expect(value(2)).toBe('');
  });

  it('disables adding at the limit', () => {
    render(<Harness initial={Array.from({ length: MAX_PAYMENT_ROWS }, () => newRow('L', 'V'))} />);
    expect((screen.getByText('Add a line').closest('button') as HTMLButtonElement).disabled).toBe(true);
    expect(screen.getByText(/most an invoice can show/)).toBeTruthy();
  });

  it('shows errors on the row they belong to', () => {
    const a = newRow('Bank', '');
    render(
      <Harness initial={[newRow('X', 'Y'), a]} errors={{ [`paymentDetails.${a.key}.value`]: 'Enter a value.' }} />,
    );
    expect(screen.getByText('Enter a value.')).toBeTruthy();
    expect(screen.getByLabelText('Value, row 2').getAttribute('aria-invalid')).toBe('true');
    expect(screen.getByLabelText('Value, row 1').getAttribute('aria-invalid')).toBe('false');
  });
});
