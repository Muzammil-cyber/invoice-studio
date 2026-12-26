import {
  addFxRate,
  type FxManualRateInput,
  getListFxRatesQueryKey,
  listFxRates,
  refreshFxRates,
  updateFinanceSettings,
  useGetFinanceSettings,
  useListCurrencies,
} from '@invoice-studio/api-client';
import { useInfiniteQuery, useMutation } from '@tanstack/react-query';
import { LoaderCircle, RefreshCw } from 'lucide-react';
import { type FormEvent, useEffect, useState } from 'react';
import { Button, Select } from '@/components/ui/controls';
import { FormError, FormField, FormSection, TextInput } from '@/components/ui/form';
import { Badge } from '@/components/ui/page';
import { Table, Td, Th } from '@/components/ui/table';
import { fieldErrors, todayISO } from '@/features/payments/model';
import { errorMessage, unwrap } from '@/lib/api';
import { formatDate } from '@/lib/format';
import { type Basis, cleanAmount } from './model';
import { useRefreshFinance } from './queries';

function useCurrencyCodes() {
  const q = useListCurrencies();
  return q.data ? unwrap(q.data) : [];
}

export function FinanceSettings() {
  const settings = useGetFinanceSettings();
  const s = settings.data ? unwrap(settings.data) : undefined;
  const currencies = useCurrencyCodes();
  const refreshAll = useRefreshFinance();
  const [reporting, setReporting] = useState('');
  const [basis, setBasis] = useState<Basis>('latest');
  useEffect(() => {
    if (!s) return;
    setReporting(s.reportingCurrency);
    // Before anything is chosen, suggest converting: that's why people set a reporting currency.
    setBasis(s.reportingCurrencyIsDefault && s.defaultBasis === 'none' ? 'latest' : (s.defaultBasis as Basis));
  }, [s]);
  const saveReporting = useMutation({
    mutationFn: async (v: { code: string; basis: Basis }) =>
      unwrap(await updateFinanceSettings({ reportingCurrency: v.code, defaultBasis: v.basis })),
    onSuccess: () => refreshAll(),
  });
  const refresh = useMutation({
    mutationFn: async () => unwrap(await refreshFxRates()),
    onSuccess: () => refreshAll(),
  });

  if (settings.isError)
    return <FormError>Finance settings could not be loaded: {errorMessage(settings.error)}</FormError>;
  if (!s) return null;
  const p = s.provider;

  return (
    <div className="grid">
      <FormSection
        title="Reporting currency"
        description="The dashboard and accounts show totals in this currency, converted at the rates you choose, and list every rate used. Records keep their own currencies."
      >
        <form
          className="flex flex-wrap items-end gap-2"
          onSubmit={(e: FormEvent) => {
            e.preventDefault();
            saveReporting.mutate({ code: reporting, basis });
          }}
        >
          <FormField
            label="Reporting currency"
            className="w-64"
            help={
              s.reportingCurrencyIsDefault ? "Not chosen yet: using the default business profile's currency" : undefined
            }
          >
            <Select value={reporting} onChange={(e) => setReporting(e.target.value)}>
              {currencies.map((c) => (
                <option key={c.code} value={c.code}>
                  {c.code} — {c.name}
                </option>
              ))}
            </Select>
          </FormField>
          <FormField label="Convert figures using" className="w-56">
            <Select value={basis} onChange={(e) => setBasis(e.target.value as Basis)}>
              <option value="latest">Latest rates</option>
              <option value="transaction_date">Rates on each date</option>
              <option value="none">Don't convert (each currency)</option>
            </Select>
          </FormField>
          <Button
            type="submit"
            variant="primary"
            disabled={
              saveReporting.isPending ||
              (reporting === s.reportingCurrency && basis === s.defaultBasis && !s.reportingCurrencyIsDefault)
            }
          >
            Save
          </Button>
        </form>
        <FormError>{saveReporting.error ? errorMessage(saveReporting.error) : null}</FormError>
        {saveReporting.isSuccess && reporting === s.reportingCurrency && basis === s.defaultBasis && (
          <p role="status" className="text-[13px] text-ink-muted">
            Saved.
          </p>
        )}
      </FormSection>

      <FormSection
        title="Exchange-rate provider"
        description="Rates are stored as dated snapshots with their source. Stale rates are refreshed when needed; you can always enter a rate by hand."
      >
        <dl className="m-0 grid grid-cols-[9rem_1fr] gap-x-4 gap-y-1.5 text-[13px]">
          <dt className="text-ink-muted">Provider</dt>
          <dd className="m-0">
            {p.configured ? (
              <a href={p.homepage} target="_blank" rel="noreferrer" className="text-accent hover:underline">
                {p.name}
              </a>
            ) : (
              'None (rates are entered by hand)'
            )}
          </dd>
          {p.configured && (
            <>
              <dt className="text-ink-muted">History</dt>
              <dd className="m-0">{p.historical ? 'Can fetch past dates' : 'Latest rates only'}</dd>
              <dt className="text-ink-muted">Last refreshed</dt>
              <dd className="m-0">
                {p.lastRefreshAt
                  ? `${new Date(p.lastRefreshAt).toLocaleString()} (rates for ${formatDate(p.lastRateDate)})`
                  : 'Never'}
              </dd>
              <dt className="text-ink-muted">Refreshed when</dt>
              <dd className="m-0">older than {p.staleAfterHours} hours</dd>
            </>
          )}
        </dl>
        {p.lastError && <FormError>{p.lastError}</FormError>}
        {p.configured && (
          <div className="flex items-center gap-3">
            <Button onClick={() => refresh.mutate()} disabled={refresh.isPending}>
              {refresh.isPending ? (
                <LoaderCircle className="size-3.5 animate-spin" aria-hidden />
              ) : (
                <RefreshCw className="size-3.5" aria-hidden />
              )}
              Refresh rates now
            </Button>
            {refresh.data && (
              <span role="status" className="text-[13px] text-ink-muted">
                {refresh.data.stored > 0
                  ? `Saved ${refresh.data.stored} rates for ${formatDate(refresh.data.date)}.`
                  : `Rates for ${formatDate(refresh.data.date)} were already saved.`}
              </span>
            )}
          </div>
        )}
        <FormError>{refresh.error ? errorMessage(refresh.error) : null}</FormError>
      </FormSection>

      <FormSection
        title="Enter a rate"
        description="Use the rate your bank or provider gave you. It is kept as its own snapshot; earlier ones stay on record."
      >
        <ManualRateForm currencies={currencies.map((c) => c.code)} defaultBase={s.reportingCurrency} />
      </FormSection>

      <section className="grid gap-3 py-6">
        <h2 className="text-[14px] font-semibold">Stored rates</h2>
        <RatesTable />
      </section>
    </div>
  );
}

function ManualRateForm({ currencies, defaultBase }: { currencies: string[]; defaultBase: string }) {
  const [form, setForm] = useState<FxManualRateInput>({
    base: 'USD',
    quote: defaultBase === 'USD' ? 'EUR' : defaultBase,
    rate: '',
    date: todayISO(),
  });
  const refreshAll = useRefreshFinance();
  const save = useMutation({
    mutationFn: async (body: FxManualRateInput) => unwrap(await addFxRate(body)),
    onSuccess: () => {
      setForm((f) => ({ ...f, rate: '' }));
      return refreshAll();
    },
  });
  const errs = fieldErrors(save.error);
  const set = (k: keyof FxManualRateInput, v: string) => setForm((f) => ({ ...f, [k]: v }));
  return (
    <form
      className="grid gap-3"
      onSubmit={(e) => {
        e.preventDefault();
        save.mutate({ ...form, rate: cleanAmount(form.rate) });
      }}
      noValidate
    >
      <div className="grid grid-cols-[6rem_6rem_1fr_10rem] items-start gap-3">
        <FormField label="From" error={errs.fields.base}>
          <Select value={form.base} onChange={(e) => set('base', e.target.value)} aria-label="Base currency">
            {currencies.map((c) => (
              <option key={c}>{c}</option>
            ))}
          </Select>
        </FormField>
        <FormField label="To" error={errs.fields.quote}>
          <Select value={form.quote} onChange={(e) => set('quote', e.target.value)} aria-label="Quote currency">
            {currencies.map((c) => (
              <option key={c}>{c}</option>
            ))}
          </Select>
        </FormField>
        <FormField label={`Rate (1 ${form.base} = ? ${form.quote})`} error={errs.fields.rate}>
          <TextInput
            inputMode="decimal"
            className="text-right tabular-nums"
            value={form.rate}
            onChange={(e) => set('rate', e.target.value)}
            aria-invalid={!!errs.fields.rate}
          />
        </FormField>
        <FormField label="Date" error={errs.fields.date}>
          <TextInput
            type="date"
            value={form.date}
            onChange={(e) => set('date', e.target.value)}
            aria-label="Rate date"
          />
        </FormField>
      </div>
      <FormError>{Object.keys(errs.fields).length ? null : errs.message}</FormError>
      <div>
        <Button type="submit" variant="primary" disabled={save.isPending}>
          Save rate
        </Button>
        {save.isSuccess && (
          <span role="status" className="ml-3 text-[13px] text-ink-muted">
            Rate saved.
          </span>
        )}
      </div>
    </form>
  );
}

function RatesTable() {
  const [currency, setCurrency] = useState('');
  const currencies = useCurrencyCodes();
  const params = { currency: currency || undefined, limit: 50 };
  const pages = useInfiniteQuery({
    queryKey: [...getListFxRatesQueryKey(params), 'pages'],
    initialPageParam: '',
    queryFn: async ({ pageParam, signal }) =>
      unwrap(await listFxRates({ ...params, cursor: pageParam || undefined }, { signal })),
    getNextPageParam: (last) => last.nextCursor || undefined,
  });
  const rows = pages.data?.pages.flatMap((p) => p.items) ?? [];
  return (
    <>
      <div className="w-48">
        <Select value={currency} onChange={(e) => setCurrency(e.target.value)} aria-label="Filter by currency">
          <option value="">All currencies</option>
          {currencies.map((c) => (
            <option key={c.code}>{c.code}</option>
          ))}
        </Select>
      </div>
      {pages.isError && <FormError>{errorMessage(pages.error)}</FormError>}
      {pages.data && rows.length === 0 ? (
        <p className="text-[13px] text-ink-muted">No rates stored yet. Refresh from the provider or enter one above.</p>
      ) : rows.length > 0 ? (
        <div className="overflow-x-auto rounded-lg border border-line bg-panel">
          <Table aria-label="Stored rates">
            <thead>
              <tr>
                <Th>Date</Th>
                <Th>Pair</Th>
                <Th className="text-right">Rate</Th>
                <Th>Source</Th>
              </tr>
            </thead>
            <tbody>
              {rows.map((r) => (
                <tr key={r.id}>
                  <Td>{formatDate(r.date)}</Td>
                  <Td>
                    1 {r.base} → {r.quote}
                  </Td>
                  <Td className="text-right tabular-nums">{r.rate}</Td>
                  <Td>{r.source === 'manual' ? <Badge tone="accent">Entered by hand</Badge> : r.source}</Td>
                </tr>
              ))}
            </tbody>
          </Table>
        </div>
      ) : null}
      {pages.hasNextPage && (
        <Button
          onClick={() => pages.fetchNextPage()}
          disabled={pages.isFetchingNextPage}
          className="justify-self-start"
        >
          Show older rates
        </Button>
      )}
    </>
  );
}
