import type { TemplateSummary } from '@invoice-studio/api-client';
import { cleanup, fireEvent, render, screen, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { Gallery, TemplatePicker } from './template-picker';

afterEach(cleanup);

const t = (id: string, name: string, extra: Partial<TemplateSummary> = {}): TemplateSummary => ({
  id,
  name,
  description: `${name} description`,
  builtin: true,
  hasDark: false,
  pageSize: 'a4',
  version: 0,
  ...extra,
});

const builtins = ['block', 'folio', 'grid', 'ledger', 'margin', 'spec'].map((id) =>
  t(id, id.charAt(0).toUpperCase() + id.slice(1)),
);
const saved = t('11111111-1111-1111-1111-111111111111', 'My Grid', { builtin: false, basedOn: 'grid', version: 3 });

describe('TemplatePicker', () => {
  it('shows only the current design in the panel', () => {
    render(<TemplatePicker templates={[...builtins, saved]} templateId={saved.id} onTemplate={() => {}} />);
    expect(screen.getByRole('button', { name: 'Change design (current: My Grid)' })).toBeTruthy();
    expect(screen.getByText('Your design, based on Grid')).toBeTruthy();
    expect(screen.queryByRole('button', { name: /^Ledger/ })).toBeNull();
  });
});

describe('Gallery', () => {
  it('separates your designs from the templates and filters by group', () => {
    render(<Gallery templates={[...builtins, saved]} templateId={saved.id} onPick={() => {}} />);
    const yours = screen.getByRole('region', { name: 'Your designs' });
    expect(within(yours).getByRole('button', { name: /My Grid/, pressed: true })).toBeTruthy();
    expect(within(screen.getByRole('region', { name: 'Templates' })).getAllByRole('button')).toHaveLength(6);
    fireEvent.click(screen.getByRole('radio', { name: 'Templates' }));
    expect(screen.queryByRole('region', { name: 'Your designs' })).toBeNull();
  });

  it('has no group filter when there are only templates', () => {
    render(<Gallery templates={builtins} templateId="grid" onPick={() => {}} />);
    expect(screen.queryByRole('radio', { name: 'Your designs' })).toBeNull();
  });

  it('searches name, description and the template a design is based on', () => {
    const onPick = vi.fn();
    render(<Gallery templates={[...builtins, saved]} templateId="grid" onPick={onPick} />);
    const search = screen.getByRole('searchbox', { name: 'Search designs' });
    fireEvent.change(search, { target: { value: 'grid' } });
    expect(screen.getAllByRole('button', { name: /Grid/ })).toHaveLength(2);
    fireEvent.change(search, { target: { value: 'zzz' } });
    expect(screen.getByText('No designs match “zzz”.')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: 'Clear search' }));
    fireEvent.click(screen.getByRole('button', { name: /^Ledger/ }));
    expect(onPick).toHaveBeenCalledWith('ledger');
  });
});
