import { type AIDocumentTerms, type AIStatus, ApiError, type Contract } from '@invoice-studio/api-client';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { applicableRows, applyBody } from './contract-terms';
import { termRows, termsText } from './document-reader';
import { preselected } from './expense-categories';
import { applyWording, WriteLinesButton } from './invoice-assistant';
import { aiErrorMessage, featureState } from './use-ai';

const status = (over: Partial<AIStatus> = {}): AIStatus => ({
  configured: true,
  provider: 'mock',
  model: 'mock',
  baseUrlHost: '',
  timeoutSeconds: 30,
  maxTokens: 16000,
  rules: [],
  features: [
    { key: 'invoice_writing', label: 'Invoice writing', description: '', enabled: true, skills: [], context: [] },
    { key: 'design', label: 'Design generation', description: '', enabled: false, skills: [], context: [] },
  ],
  ...over,
});

describe('featureState', () => {
  it('is off with a reason when AI is not configured', () => {
    const s = featureState(status({ configured: false }), 'invoice_writing');
    expect(s.available).toBe(false);
    expect(s.reason).toMatch(/AI_PROVIDER/);
  });
  it('is off when the feature switch is off', () => {
    const s = featureState(status(), 'design');
    expect(s.available).toBe(false);
    expect(s.reason).toBe('Design generation is turned off. Turn it on in Settings → AI.');
  });
  it('is on when configured and switched on', () => {
    expect(featureState(status(), 'invoice_writing').available).toBe(true);
  });
});

describe('applyWording', () => {
  it('changes only descriptions and details, by position', () => {
    const lines = [
      { key: 'a', description: 'web', details: '', quantity: '12', unit: 'h', unitPrice: '95.00' },
      { key: 'b', description: 'hosting', details: '', quantity: '1', unit: '', unitPrice: '20' },
    ];
    const out = applyWording(lines, [
      { description: 'Homepage redesign', details: 'Two rounds', quantity: '999', unit: 'x', unitPrice: '1' },
    ]);
    expect(out[0]).toEqual({ ...lines[0], description: 'Homepage redesign', details: 'Two rounds' });
    expect(out[1]).toBe(lines[1]);
  });
});

describe('document terms', () => {
  const field = (value: string, excerpt = value) => ({ value, excerpt, excerptVerified: true });
  const empty = field('', '');
  const terms: AIDocumentTerms = {
    parties: [field('Example Studio LLC')],
    rate: field('95.00 per hour'),
    rateAmount: field('95.00'),
    rateUnit: field('hour'),
    currency: field('USD'),
    paymentTermsDays: field('30'),
    startDate: empty,
    endDate: empty,
    billingFrequency: field('monthly'),
    notes: [],
    warnings: [],
    source: 'text',
    pages: 0,
    truncated: false,
  };
  it('lists only the terms that were found', () => {
    const rows = termRows(terms);
    expect(rows.map((r) => r.label)).toEqual([
      'Party 1',
      'Rate',
      'Rate amount',
      'Rate per',
      'Currency',
      'Payment terms (days)',
      'Billing frequency',
    ]);
    expect(termsText(rows)).toContain('Payment terms (days): 30');
  });

  const contract = {
    id: 'c1',
    clientId: 'cl1',
    title: 'Agreement',
    rate: null,
    rateUnit: '',
    currency: null,
    paymentTerms: 14,
    billingFrequency: '',
    startDate: null,
    endDate: null,
    projectId: null,
    files: [],
  } as unknown as Contract;

  it('maps terms to contract and project fields', () => {
    const rows = applicableRows({ ...terms, notes: [field('Late fees apply.')] }, contract);
    expect(rows.map((r) => r.key)).toEqual([
      'rate',
      'rateUnit',
      'currency',
      'paymentTerms',
      'billingFrequency',
      'note-0',
    ]);
    expect(rows.find((r) => r.key === 'rate')?.project).toBe('hourlyRate');
    expect(rows.find((r) => r.key === 'paymentTerms')?.current).toBe('14 days');
  });

  it('keeps a rate that is not per hour off the project', () => {
    const rows = applicableRows({ ...terms, rateUnit: field('day') }, contract);
    const rate = rows.find((r) => r.key === 'rate');
    expect(rate?.project).toBeUndefined();
    expect(rate?.projectNote).toMatch(/hourly/);
  });

  it('sends only the ticked fields, each with its excerpt', () => {
    const rows = applicableRows({ ...terms, paymentTermsDays: field('30', 'within 30 days') }, contract);
    const body = applyBody(rows, { rate: true }, { rate: true, paymentTerms: true }, { kind: 'new', name: 'Web' });
    expect(body.contract).toEqual([{ field: 'rate', value: '95.00', excerpt: '95.00' }]);
    expect(body.project).toEqual({
      name: 'Web',
      terms: [
        { field: 'hourlyRate', value: '95.00', excerpt: '95.00' },
        { field: 'paymentTerms', value: '30', excerpt: 'within 30 days' },
      ],
    });
    expect(applyBody(rows, {}, { rate: true }, { kind: 'none' }).project).toBeUndefined();
  });
});

describe('expense categories', () => {
  const s = (expenseId: string, category: string, isNew: boolean, confidence: 'low' | 'medium' | 'high') => ({
    expenseId,
    category,
    isNew,
    confidence,
    date: '2026-11-03',
    vendor: '',
    description: '',
    amount: '1.00',
    currency: 'USD',
    currentCategory: '',
    reason: '',
  });
  it('pre-selects only confident suggestions of existing categories', () => {
    expect(
      preselected([
        s('a', 'Software', false, 'high'),
        s('b', 'Travel', true, 'high'),
        s('c', 'Meals', false, 'low'),
        s('d', '', false, 'medium'),
      ]),
    ).toEqual({ a: true });
  });
});

describe('aiErrorMessage', () => {
  it('joins field problems for validation errors', () => {
    const err = new ApiError(422, { detail: 'validation failed', errors: [{ message: 'expected length >= 3' }] });
    expect(aiErrorMessage(err)).toBe('expected length >= 3');
  });
  it('keeps the server explanation otherwise', () => {
    const err = new ApiError(403, { detail: 'Invoice writing is turned off. Turn it on in Settings → AI.' });
    expect(aiErrorMessage(err)).toMatch(/Settings → AI/);
  });
});

describe('WriteLinesButton', () => {
  let bodies: unknown[] = [];
  beforeEach(() => {
    bodies = [];
    vi.stubGlobal(
      'fetch',
      vi.fn(async (url: string, init: RequestInit = {}) => {
        const json = (body: unknown) =>
          new Response(JSON.stringify(body), { status: 200, headers: { 'content-type': 'application/json' } });
        if (url.endsWith('/api/v1/ai/status')) return json(status());
        bodies.push(JSON.parse(String(init.body)));
        return json({
          lines: [
            { description: 'Homepage redesign', details: 'From notes', quantity: '12', unit: 'h', unitPrice: '95.00' },
          ],
        });
      }),
    );
  });
  afterEach(() => {
    cleanup();
    vi.unstubAllGlobals();
  });

  it('sends the lines with their figures and applies only the wording', async () => {
    // jsdom has no <dialog> methods.
    HTMLDialogElement.prototype.showModal ??= function (this: HTMLDialogElement) {
      this.open = true;
    };
    HTMLDialogElement.prototype.close ??= function (this: HTMLDialogElement) {
      this.open = false;
    };
    const onApply = vi.fn();
    const lines = [{ key: 'a', description: 'web', details: '', quantity: '12', unit: 'h', unitPrice: '95.00' }];
    render(
      <QueryClientProvider client={new QueryClient()}>
        <WriteLinesButton invoiceId="inv-1" currency="USD" lines={lines} onApply={onApply} />
      </QueryClientProvider>,
    );
    fireEvent.click(await screen.findByRole('button', { name: /write descriptions from notes/i }));
    fireEvent.change(screen.getByLabelText(/your notes/i), { target: { value: 'redid the homepage' } });
    fireEvent.click(screen.getByRole('button', { name: 'Write descriptions' }));
    fireEvent.click(await screen.findByRole('button', { name: 'Use these descriptions' }));
    await waitFor(() => expect(onApply).toHaveBeenCalled());
    expect(bodies[0]).toMatchObject({ invoiceId: 'inv-1', lines: [{ quantity: '12', unitPrice: '95.00' }] });
    expect(onApply.mock.calls[0]?.[0]).toEqual([
      { ...lines[0], description: 'Homepage redesign', details: 'From notes' },
    ]);
  });
});
