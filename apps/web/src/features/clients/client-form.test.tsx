import { ApiError } from '@invoice-studio/api-client';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { Balances } from './balances';
import { ClientForm } from './client-form';
import { emptyClient } from './form-state';

afterEach(cleanup);

beforeEach(() => {
  // The form loads the currency list.
  vi.stubGlobal(
    'fetch',
    vi.fn(
      async () =>
        new Response(JSON.stringify([{ code: 'EUR', name: 'Euro', minorUnits: 2 }]), {
          headers: { 'content-type': 'application/json' },
        }),
    ),
  );
});

function renderForm(onSave: (body: unknown) => Promise<unknown>) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={qc}>
      <ClientForm
        initial={emptyClient}
        onSave={onSave}
        actions={
          <button type="submit" className="x">
            Save
          </button>
        }
      />
    </QueryClientProvider>,
  );
}

describe('ClientForm', () => {
  it('asks for a name before sending anything', async () => {
    const onSave = vi.fn(async () => {});
    renderForm(onSave);
    fireEvent.click(screen.getByText('Save'));
    expect(await screen.findByText("Enter the client's name.")).toBeTruthy();
    expect(onSave).not.toHaveBeenCalled();
  });

  it('sends the values and shows server messages next to fields', async () => {
    const onSave = vi.fn(async () => {
      throw new ApiError(422, { errors: [{ location: 'body.email', message: '“x” is not an email address.' }] });
    });
    renderForm(onSave);
    fireEvent.change(screen.getByRole('textbox', { name: /^Name/ }), { target: { value: 'Acme' } });
    fireEvent.change(screen.getByLabelText('Email'), { target: { value: 'x' } });
    await waitFor(() => expect(screen.getByRole('option', { name: 'EUR — Euro' })).toBeTruthy());
    fireEvent.change(screen.getByLabelText('Currency'), { target: { value: 'EUR' } });
    fireEvent.click(screen.getByText('Save'));
    expect(await screen.findByText('“x” is not an email address.')).toBeTruthy();
    expect(onSave).toHaveBeenCalledWith(expect.objectContaining({ name: 'Acme', email: 'x', defaultCurrency: 'EUR' }));
    expect(screen.getByRole('textbox', { name: /^Email/ }).getAttribute('aria-invalid')).toBe('true');
  });
});

describe('Balances', () => {
  it('shows a dash when there is nothing', () => {
    render(<Balances amounts={[]} />);
    expect(screen.getByText('—')).toBeTruthy();
  });

  it('formats each currency from the server string', () => {
    render(
      <Balances
        amounts={[
          { currency: 'EUR', amount: '75.50' },
          { currency: 'USD', amount: '1500.00' },
        ]}
      />,
    );
    expect(screen.getByText(/75\.50/)).toBeTruthy();
    expect(screen.getByText(/1,500\.00/)).toBeTruthy();
  });
});
