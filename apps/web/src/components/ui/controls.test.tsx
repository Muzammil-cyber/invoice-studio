import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { Segmented, Switch } from './controls';

afterEach(cleanup);

describe('Segmented', () => {
  const options = [
    { value: 'default', label: 'Light' },
    { value: 'dark', label: 'Dark', disabled: true, title: 'This design has one look for both themes' },
  ] as const;

  it('marks the current option as checked', () => {
    render(<Segmented label="Variant" value="default" options={[...options]} onChange={() => {}} />);
    expect((screen.getByLabelText('Light') as HTMLInputElement).checked).toBe(true);
    expect((screen.getByLabelText('Dark') as HTMLInputElement).checked).toBe(false);
  });

  it('reports changes and ignores disabled options', () => {
    const onChange = vi.fn();
    render(
      <Segmented
        label="Sample"
        value="short"
        options={[
          { value: 'short', label: '1 line' },
          { value: 'long', label: '30 lines' },
        ]}
        onChange={onChange}
      />,
    );
    fireEvent.click(screen.getByLabelText('30 lines'));
    expect(onChange).toHaveBeenCalledWith('long');

    render(<Segmented label="Variant" value="default" options={[...options]} onChange={onChange} />);
    expect((screen.getByLabelText('Dark') as HTMLInputElement).disabled).toBe(true);
  });
});

describe('Switch', () => {
  it('keeps its size when the label wraps', () => {
    render(<Switch checked label="A long label that wraps onto two lines" onChange={() => {}} />);
    expect(screen.getByRole('switch').className).toContain('shrink-0');
  });
});
