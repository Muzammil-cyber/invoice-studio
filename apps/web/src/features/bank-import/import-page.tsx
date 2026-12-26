import {
  type BankImportMapping,
  type BankImportMappingDateFormat,
  type BankImportPreview,
  type BankImportResult,
  type BankImportRow,
  useGetFinanceAccount,
} from '@invoice-studio/api-client';
import { keepPreviousData, useMutation, useQuery } from '@tanstack/react-query';
import { Link } from '@tanstack/react-router';
import { ArrowLeft, FileUp, LoaderCircle } from 'lucide-react';
import { useId, useState } from 'react';
import { Button, buttonVariants, Field, Select, Switch } from '@/components/ui/controls';
import { FormError } from '@/components/ui/form';
import { Badge, PageBody, PageHeader } from '@/components/ui/page';
import { Table, Td, Th } from '@/components/ui/table';
import { useRefreshFinance } from '@/features/finance/queries';
import { errorMessage, unwrap } from '@/lib/api';
import { formatDate, formatMoney } from '@/lib/format';
import { commitStatement, previewStatement } from './api';
import { COLUMN_FIELDS, mappingProblems, setColumn } from './mapping';

// Import a CSV bank statement into an account: upload, match columns, check the
// rows (duplicates of transactions already on the account are skipped), import.

const dryRunKey = (accountId: string, f: File | null, m: BankImportMapping) =>
  ['bank-import-dry-run', accountId, f?.name, f?.size, f?.lastModified, m] as const;

export function StatementImport({ accountId }: { accountId: string }) {
  const account = useGetFinanceAccount(accountId);
  const a = account.data ? unwrap(account.data) : undefined;
  const refresh = useRefreshFinance();
  const [file, setFile] = useState<File | null>(null);
  const [first, setFirst] = useState<BankImportPreview | null>(null);
  const [mapping, setMapping] = useState<BankImportMapping>({});
  const [save, setSave] = useState(true);
  const [result, setResult] = useState<BankImportResult | null>(null);

  const upload = useMutation({
    mutationFn: (f: File) => previewStatement(accountId, f),
    onSuccess: (p, f) => {
      setFile(f);
      setFirst(p);
      setMapping(p.mapping);
    },
  });
  const problems = mappingProblems(mapping);
  const dryRun = useQuery({
    queryKey: dryRunKey(accountId, file, mapping),
    queryFn: ({ signal }) => previewStatement(accountId, file as File, mapping, signal),
    enabled: first != null && file != null && problems.length === 0 && !result,
    placeholderData: keepPreviousData,
    retry: false,
    staleTime: Number.POSITIVE_INFINITY,
  });
  const commit = useMutation({
    mutationFn: () => commitStatement(accountId, file as File, mapping, save),
    onSuccess: async (r) => {
      setResult(r);
      await refresh();
    },
  });

  function startOver() {
    setFile(null);
    setFirst(null);
    setMapping({});
    setResult(null);
    upload.reset();
    commit.reset();
  }

  const preview = problems.length === 0 ? dryRun.data : undefined;
  const ready = preview && preview.mappingErrors.length === 0 ? preview.summary.ok : 0;
  const back = (
    <Link
      to="/accounts/$accountId"
      params={{ accountId }}
      className={buttonVariants({ variant: 'ghost' })}
      aria-label="Back to the account"
    >
      <ArrowLeft className="size-3.5" aria-hidden />
      {a?.name ?? 'Account'}
    </Link>
  );

  return (
    <>
      <PageHeader
        title="Import a bank statement"
        description={
          a
            ? `Add the rows of a CSV statement to ${a.name} (${a.currency}). Rows already on the account are skipped. Nothing is saved until you choose Import.`
            : undefined
        }
        actions={back}
      />
      <PageBody className="grid max-w-5xl gap-8">
        {account.isError && <FormError>{errorMessage(account.error)}</FormError>}

        {!first && !result && <Upload onFile={(f) => upload.mutate(f)} busy={upload.isPending} error={upload.error} />}

        {first && !result && (
          <>
            <section className="grid gap-3">
              <div className="flex flex-wrap items-baseline justify-between gap-2">
                <h2 className="text-[15px] font-semibold">Match columns</h2>
                <p className="text-[13px] text-ink-muted">
                  {file?.name}: {first.headers.length} columns, {first.summary.total}{' '}
                  {first.summary.total === 1 ? 'row' : 'rows'},{' '}
                  {first.delimiter === 'tab' ? 'tab' : `“${first.delimiter}”`} separated
                </p>
              </div>
              <p className="max-w-prose text-[13px] text-ink-muted">
                {first.savedMapping
                  ? 'Using the columns you chose last time for this account. Check them against the sample below.'
                  : 'We matched what we could from the column names. Check each one against the sample below.'}
              </p>
              <MappingForm preview={first} mapping={mapping} onChange={setMapping} />
              <Sample preview={first} />
            </section>

            <section className="grid gap-3">
              <h2 className="text-[15px] font-semibold">Check the rows</h2>
              {problems.length > 0 ? (
                <ul className="text-[13px] text-ink-muted">
                  {problems.map((p) => (
                    <li key={p}>{p}</li>
                  ))}
                </ul>
              ) : dryRun.isError ? (
                <FormError>The rows couldn't be checked: {errorMessage(dryRun.error)}</FormError>
              ) : !preview ? (
                <p className="flex items-center gap-2 text-[13px] text-ink-muted">
                  <LoaderCircle className="size-4 animate-spin" aria-hidden /> Checking rows…
                </p>
              ) : (
                <DryRun preview={preview} stale={dryRun.isFetching} />
              )}
            </section>

            <div className="grid gap-3 border-t border-line pt-6">
              {commit.isError && <FormError>Nothing was imported: {errorMessage(commit.error)}</FormError>}
              <div className="w-80">
                <Switch label="Remember these columns for this account" checked={save} onChange={setSave} />
              </div>
              <div className="flex flex-wrap items-center gap-2">
                <Button
                  variant="primary"
                  disabled={ready === 0 || dryRun.isFetching || commit.isPending}
                  onClick={() => commit.mutate()}
                >
                  {commit.isPending ? 'Importing…' : `Import ${ready} ${ready === 1 ? 'transaction' : 'transactions'}`}
                </Button>
                <Button variant="ghost" onClick={startOver}>
                  Choose another file
                </Button>
              </div>
            </div>
          </>
        )}

        {result && (
          <section className="grid gap-4" aria-label="Import result">
            <p className="text-[15px] font-semibold" data-testid="import-result">
              {result.imported === 0
                ? 'Nothing new to import.'
                : `Imported ${result.imported} ${result.imported === 1 ? 'transaction' : 'transactions'}.`}
            </p>
            <ul className="text-[13px] text-ink-muted">
              {result.duplicates > 0 && (
                <li>
                  {result.duplicates} {result.duplicates === 1 ? 'row was' : 'rows were'} already on the account and
                  skipped.
                </li>
              )}
              {result.invalid > 0 && (
                <li>
                  {result.invalid} {result.invalid === 1 ? 'row had' : 'rows had'} a problem and{' '}
                  {result.invalid === 1 ? 'was' : 'were'} skipped.
                </li>
              )}
            </ul>
            {result.skipped.length > 0 && <RowsTable rows={result.skipped} currency={a?.currency ?? ''} />}
            <div className="flex flex-wrap gap-2">
              <Link
                to="/accounts/$accountId/reconcile"
                params={{ accountId }}
                className={buttonVariants({ variant: 'primary' })}
              >
                Reconcile
              </Link>
              <Link to="/accounts/$accountId" params={{ accountId }} className={buttonVariants()}>
                Back to the account
              </Link>
              <Button variant="ghost" onClick={startOver}>
                Import another file
              </Button>
            </div>
          </section>
        )}
      </PageBody>
    </>
  );
}

function Upload({ onFile, busy, error }: { onFile: (f: File) => void; busy: boolean; error: unknown }) {
  const id = useId();
  return (
    <section className="grid max-w-xl gap-3">
      <label
        htmlFor={id}
        className="grid cursor-pointer justify-items-center gap-2 rounded-lg border border-dashed border-line-strong bg-panel px-6 py-10 text-center hover:border-accent"
      >
        {busy ? (
          <LoaderCircle className="size-6 animate-spin text-ink-muted" aria-hidden />
        ) : (
          <FileUp className="size-6 text-ink-muted" aria-hidden />
        )}
        <span className="text-[14px] font-medium">{busy ? 'Reading the file…' : 'Choose a CSV statement'}</span>
        <span className="text-[12px] text-ink-muted">
          Export it from your bank's website as CSV. At most 5 MB and 20,000 rows.
        </span>
      </label>
      <input
        id={id}
        type="file"
        accept=".csv,text/csv"
        className="sr-only"
        aria-label="CSV statement"
        disabled={busy}
        onChange={(e) => {
          const f = e.target.files?.[0];
          if (f) onFile(f);
          e.target.value = '';
        }}
      />
      {error ? <FormError>{errorMessage(error)}</FormError> : null}
    </section>
  );
}

function MappingForm({
  preview,
  mapping,
  onChange,
}: {
  preview: BankImportPreview;
  mapping: BankImportMapping;
  onChange: (m: BankImportMapping) => void;
}) {
  return (
    <div className="grid gap-4">
      <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
        {COLUMN_FIELDS.map((f) => (
          <Field key={f.field} label={f.label} hint={f.help.length < 12 ? f.help : undefined}>
            <Select
              aria-label={`${f.label} column`}
              value={mapping[f.field] === undefined ? '' : String(mapping[f.field])}
              onChange={(e) =>
                onChange(setColumn(mapping, f.field, e.target.value === '' ? undefined : Number(e.target.value)))
              }
            >
              <option value="">Not in the file</option>
              {preview.headers.map((h, i) => (
                // biome-ignore lint/suspicious/noArrayIndexKey: columns are positional
                <option key={i} value={i}>
                  {h || `Column ${i + 1}`}
                </option>
              ))}
            </Select>
          </Field>
        ))}
      </div>
      <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
        <Field label="Date format">
          <Select
            aria-label="Date format"
            value={mapping.dateFormat ?? ''}
            onChange={(e) => onChange({ ...mapping, dateFormat: e.target.value as BankImportMappingDateFormat })}
          >
            {preview.dateFormats.map((d) => (
              <option key={d.value} value={d.value}>
                {d.value} ({d.example}){d.fits ? ' · fits' : ''}
              </option>
            ))}
          </Select>
        </Field>
        <Field label="Decimal separator">
          <Select
            aria-label="Decimal separator"
            value={mapping.decimalSeparator ?? 'dot'}
            onChange={(e) => onChange({ ...mapping, decimalSeparator: e.target.value as 'dot' | 'comma' })}
          >
            <option value="dot">Dot: 1,234.50</option>
            <option value="comma">Comma: 1.234,50</option>
          </Select>
        </Field>
        <div className="self-end sm:col-span-2">
          <Switch
            label="Money out is shown as positive (flip signs)"
            checked={mapping.flipSign ?? false}
            onChange={(v) => onChange({ ...mapping, flipSign: v })}
          />
        </div>
      </div>
    </div>
  );
}

function Sample({ preview }: { preview: BankImportPreview }) {
  if (preview.sampleRows.length === 0) return null;
  return (
    <details>
      <summary className="cursor-pointer text-[13px] text-accent">The file's first rows</summary>
      <div className="mt-2 overflow-x-auto rounded-lg border border-line bg-panel">
        <Table aria-label="Sample rows">
          <thead>
            <tr>
              {preview.headers.map((h, i) => (
                // biome-ignore lint/suspicious/noArrayIndexKey: columns are positional
                <Th key={i}>{h || `Column ${i + 1}`}</Th>
              ))}
            </tr>
          </thead>
          <tbody>
            {preview.sampleRows.map((r, i) => (
              // biome-ignore lint/suspicious/noArrayIndexKey: rows are positional
              <tr key={i}>
                {r.map((c, j) => (
                  // biome-ignore lint/suspicious/noArrayIndexKey: columns are positional
                  <Td key={j} className="whitespace-nowrap">
                    {c}
                  </Td>
                ))}
              </tr>
            ))}
          </tbody>
        </Table>
      </div>
    </details>
  );
}

function DryRun({ preview, stale }: { preview: BankImportPreview; stale: boolean }) {
  const s = preview.summary;
  return (
    <div className={`grid gap-3 ${stale ? 'opacity-60' : ''}`}>
      {preview.mappingErrors.length > 0 ? (
        <FormError>
          {preview.mappingErrors.map((e) => (
            <div key={e.field}>{e.message}</div>
          ))}
        </FormError>
      ) : (
        <p className="text-[13px]" data-testid="import-summary">
          {s.ok} to import · {s.duplicates} already on the account · {s.invalid} with problems
        </p>
      )}
      <RowsTable rows={preview.rows} currency={preview.currency} />
      {preview.truncated && <p className="text-[12px] text-ink-muted">Only the first rows with problems are shown.</p>}
    </div>
  );
}

const statusBadge: Record<string, { tone: 'accent' | 'warn' | 'danger' | 'neutral'; label: string }> = {
  ok: { tone: 'accent', label: 'New' },
  duplicate: { tone: 'neutral', label: 'Already on the account' },
  invalid: { tone: 'danger', label: 'Problem' },
};

function RowsTable({ rows, currency }: { rows: BankImportRow[]; currency: string }) {
  if (rows.length === 0) return null;
  return (
    <div className="overflow-x-auto rounded-lg border border-line bg-panel">
      <Table aria-label="Statement rows">
        <thead>
          <tr>
            <Th className="w-14">Row</Th>
            <Th>Date</Th>
            <Th>Description</Th>
            <Th className="text-right">Amount</Th>
            <Th>Status</Th>
          </tr>
        </thead>
        <tbody>
          {rows.map((r) => (
            <tr key={r.row}>
              <Td className="text-ink-muted tabular-nums">{r.row}</Td>
              <Td className="whitespace-nowrap">{r.date ? formatDate(r.date) : '—'}</Td>
              <Td>
                {r.description}
                {r.reference && <div className="text-[12px] text-ink-muted">Ref {r.reference}</div>}
              </Td>
              <Td className="text-right tabular-nums">{r.amount ? formatMoney(r.amount, currency) : '—'}</Td>
              <Td>
                <Badge tone={statusBadge[r.status]?.tone ?? 'neutral'}>
                  {statusBadge[r.status]?.label ?? r.status}
                </Badge>
                {r.problems.length > 0 && <div className="text-[12px] text-danger">{r.problems.join(' ')}</div>}
              </Td>
            </tr>
          ))}
        </tbody>
      </Table>
    </div>
  );
}
