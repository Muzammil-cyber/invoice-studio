import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import type { ReactNode } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { InvoicePayments } from './invoice-payments';
import { RecordPaymentForm } from './record-payment-dialog';

// The panel links to payment pages; a plain anchor is enough here.
vi.mock('@tanstack/react-router', () => ({
  Link: ({ children, className }: { children: ReactNode; className?: string }) => (
    <a href="/payments/x" className={className}>
      {children}
    </a>
  ),
}));

type Call = { url: string; method: string; body?: Record<string, unknown>; headers: Headers };
let calls: Call[] = [];
let respond: (c: Call) => { status: number; body: unknown };

function json(status: number, body: unknown) {
  return new Response(JSON.stringify(body), { status, headers: { 'content-type': 'application/json' } });
}

beforeEach(() => {
  calls = [];
  vi.stubGlobal(
    'fetch',
    vi.fn(async (url: string, init: RequestInit = {}) => {
      const c: Call = {
        url,
        method: init.method ?? 'GET',
        body: init.body ? JSON.parse(String(init.body)) : undefined,
        headers: new Headers(init.headers),
      };
      calls.push(c);
      const r = respond(c);
      return json(r.status, r.body);
    }),
  );
  // jsdom has no <dialog> methods.
  HTMLDialogElement.prototype.showModal ??= function (this: HTMLDialogElement) {
    this.open = true;
  };
  HTMLDialogElement.prototype.close ??= function (this: HTMLDialogElement) {
    this.open = false;
  };
});

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

function wrap(ui: ReactNode) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(<QueryClientProvider client={qc}>{ui}</QueryClientProvider>);
}

const dryRunResult = (unallocated: string) => ({
  id: 'p1',
  clientId: 'c1',
  clientName: 'Acme',
  currency: 'USD',
  amount: '1000.00',
  allocated: '950.00',
  unallocated,
  receivedOn: '2027-01-15',
  method: '',
  reference: '',
  notes: '',
  status: 'partial',
  voidReason: '',
  createdAt: '2027-01-15T00:00:00Z',
  updatedAt: '2027-01-15T00:00:00Z',
  allocations: [
    {
      id: 'a1',
      paymentId: 'p1',
      invoiceId: 'i1',
      invoiceNumber: 'INV-001',
      invoiceStatus: 'issued',
      currency: 'USD',
      amount: '950.00',
      released: false,
      createdAt: '2027-01-15T00:00:00Z',
    },
  ],
});

const props = {
  invoiceId: 'i1',
  currency: 'USD',
  total: '950.00',
  amountPaid: '0.00',
  balance: '950.00',
  clientId: 'c1',
};

describe('InvoicePayments', () => {
  it('only explains when to record payments on a draft, and renders nothing for void', () => {
    respond = () => ({ status: 500, body: {} });
    const { container, rerender } = wrap(<InvoicePayments {...props} status="draft" />);
    expect(screen.getByText('Payments can be recorded once the invoice is issued.')).toBeTruthy();
    rerender(
      <QueryClientProvider client={new QueryClient()}>
        <InvoicePayments {...props} status="void" />
      </QueryClientProvider>,
    );
    expect(container.textContent).toBe('');
    expect(calls).toHaveLength(0);
  });

  it('offers the credit the server reports and applies it', async () => {
    respond = (c) =>
      c.url.endsWith('/apply-credit')
        ? { status: 200, body: {} }
        : {
            status: 200,
            body: {
              invoiceId: 'i1',
              clientId: 'c1',
              status: 'issued',
              currency: 'USD',
              total: '600.00',
              amountPaid: '0.00',
              balance: '600.00',
              availableCredit: '50.00',
              payments: [],
            },
          };
    wrap(<InvoicePayments {...props} status="issued" total="600.00" balance="600.00" />);
    const button = await screen.findByRole('button', { name: /Apply credit \(\$50\.00 available\)/ });
    fireEvent.click(button);
    await waitFor(() => expect(calls.some((c) => c.url === '/api/v1/clients/c1/apply-credit')).toBe(true));
    expect(calls.find((c) => c.url.endsWith('/apply-credit'))?.body).toEqual({ invoiceId: 'i1' });
  });
});

describe('RecordPaymentForm', () => {
  it('prefills the balance and shows what becomes credit from a server dry run', async () => {
    respond = () => ({ status: 201, body: dryRunResult('50.00') });
    wrap(
      <RecordPaymentForm
        invoice={{ id: 'i1', clientId: 'c1', currency: 'USD', balance: '950.00' }}
        onClose={() => {}}
      />,
    );
    const amount = screen.getByLabelText(/Amount received/) as HTMLInputElement;
    expect(amount.value).toBe('950.00');
    fireEvent.change(amount, { target: { value: '1000' } });

    // The preview follows what was typed (debounced), and its text comes from the server's answer.
    await waitFor(() => expect(calls.some((c) => c.body?.dryRun === true && c.body.amount === '1000')).toBe(true));
    expect(calls.find((c) => c.body?.amount === '1000')?.body).toEqual({
      clientId: 'c1',
      currency: 'USD',
      amount: '1000',
      receivedOn: expect.stringMatching(/^\d{4}-\d{2}-\d{2}$/),
      invoiceId: 'i1',
      dryRun: true,
    });
    expect(await screen.findByText('$50.00 becomes client credit')).toBeTruthy();
    expect(screen.getByText(/applied to this invoice/)).toBeTruthy();
  });

  it('records with an idempotency key and shows server errors', async () => {
    respond = (c) =>
      c.body?.dryRun
        ? { status: 201, body: dryRunResult('0.00') }
        : { status: 409, body: { status: 409, detail: 'This payment is voided, so it can’t be changed.' } };
    const onClose = vi.fn();
    wrap(
      <RecordPaymentForm
        invoice={{ id: 'i1', clientId: 'c1', currency: 'USD', balance: '950.00' }}
        onClose={onClose}
      />,
    );
    fireEvent.click(screen.getByRole('button', { name: 'Record payment' }));
    expect(await screen.findByRole('alert')).toBeTruthy();
    const real = calls.find((c) => c.method === 'POST' && !c.body?.dryRun);
    expect(real?.headers.get('Idempotency-Key')).toBeTruthy();
    expect(onClose).not.toHaveBeenCalled();
  });
});
