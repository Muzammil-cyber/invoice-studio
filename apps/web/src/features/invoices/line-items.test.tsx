import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { useState } from 'react';
import { afterEach, describe, expect, it } from 'vitest';
import { emptyLine, type LineState } from './form-state';
import { LineItemsEditor } from './line-items';

afterEach(cleanup);

function Harness({ initial }: { initial: LineState[] }) {
  const [lines, setLines] = useState(initial);
  return (
    <>
      <LineItemsEditor lines={lines} onChange={setLines} amounts={{}} errors={{}} />
      <output data-testid="order">{lines.map((l) => l.description || '_').join(',')}</output>
    </>
  );
}

const named = (d: string): LineState => ({ ...emptyLine(), description: d });

describe('LineItemsEditor', () => {
  it('adds a line when Enter is pressed in a rate', () => {
    render(<Harness initial={[named('A')]} />);
    fireEvent.keyDown(screen.getByLabelText('Rate, line 1'), { key: 'Enter' });
    expect(screen.getByTestId('order').textContent).toBe('A,_');
    expect(screen.getByLabelText('Description, line 2')).toBeTruthy();
  });

  it('moves a line with Alt+arrow keys and with the buttons', () => {
    render(<Harness initial={[named('A'), named('B'), named('C')]} />);
    fireEvent.keyDown(screen.getByLabelText('Description, line 3'), { key: 'ArrowUp', altKey: true });
    expect(screen.getByTestId('order').textContent).toBe('A,C,B');
    fireEvent.click(screen.getByLabelText('Move line 1 down'));
    expect(screen.getByTestId('order').textContent).toBe('C,A,B');
    expect((screen.getByLabelText('Move line 1 up') as HTMLButtonElement).disabled).toBe(true);
  });

  it('edits and removes lines', () => {
    render(<Harness initial={[named('A'), named('B')]} />);
    fireEvent.change(screen.getByLabelText('Description, line 2'), { target: { value: 'Bee' } });
    expect(screen.getByTestId('order').textContent).toBe('A,Bee');
    fireEvent.click(screen.getByLabelText('Remove line 1'));
    expect(screen.getByTestId('order').textContent).toBe('Bee');
  });

  it('shows row errors with the line number', () => {
    const l = named('A');
    render(
      <LineItemsEditor
        lines={[l]}
        onChange={() => {}}
        amounts={{ [l.key]: '950.00' }}
        errors={{ [`lines.${l.key}.quantity`]: 'the quantity must be greater than 0' }}
      />,
    );
    expect(screen.getByText('Line 1: the quantity must be greater than 0')).toBeTruthy();
    expect(screen.getByLabelText('Quantity, line 1').getAttribute('aria-invalid')).toBe('true');
    expect(screen.getByText('950.00')).toBeTruthy();
  });
});
