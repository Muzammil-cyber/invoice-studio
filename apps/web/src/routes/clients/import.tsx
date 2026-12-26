import type {
  ClientImportCommitOutputBody,
  ClientImportMapping,
  ClientImportPreviewOutputBody,
  ClientImportRow,
} from '@invoice-studio/api-client';
import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { createFileRoute, Link } from '@tanstack/react-router';
import { ArrowLeft, Check, FileUp, LoaderCircle } from 'lucide-react';
import { type ReactNode, useId, useState } from 'react';
import { Button, buttonVariants, Select } from '@/components/ui/controls';
import { FormError } from '@/components/ui/form';
import { Badge, PageBody, PageHeader } from '@/components/ui/page';
import { Table, Td, Th } from '@/components/ui/table';
import { countryName } from '@/features/clients/countries';
import { commitImport, previewImport } from '@/features/clients/import-api';
import { assignColumn, canImport, IMPORT_FIELDS, unusedColumns } from '@/features/clients/import-mapping';
import { invalidateClients } from '@/features/clients/queries';
import { errorMessage } from '@/lib/api';
import { cn } from '@/lib/cn';

export const Route = createFileRoute('/clients/import')({ component: ImportClients });

type Step = 'upload' | 'map' | 'done';

const dryRunKey = (f: File | null, m: ClientImportMapping) =>
  ['client-import-dry-run', f?.name, f?.size, f?.lastModified, m] as const;

function ImportClients() {
  const queryClient = useQueryClient();
  const [file, setFile] = useState<File | null>(null);
  const [first, setFirst] = useState<ClientImportPreviewOutputBody | null>(null);
  const [mapping, setMapping] = useState<ClientImportMapping>({});
  const [result, setResult] = useState<ClientImportCommitOutputBody | null>(null);
  const step: Step = result ? 'done' : first ? 'map' : 'upload';

  const upload = useMutation({
    mutationFn: (f: File) => previewImport(f),
    onSuccess: (p, f) => {
      // The first answer is already the dry run for the suggested mapping.
      if (p.mappingErrors.length === 0) {
        queryClient.setQueryData(dryRunKey(f, p.suggestedMapping), p);
      }
      setFile(f);
      setFirst(p);
      setMapping(p.suggestedMapping);
    },
  });

  // The dry run, again whenever the mapping changes.
  const dryRun = useQuery({
    queryKey: dryRunKey(file, mapping),
    queryFn: ({ signal }) => previewImport(file as File, mapping, signal),
    enabled: step === 'map' && file != null && canImport(mapping),
    placeholderData: keepPreviousData,
    retry: false,
    staleTime: Number.POSITIVE_INFINITY,
  });

  const commit = useMutation({
    mutationFn: () => commitImport(file as File, mapping),
    onSuccess: async (r) => {
      setResult(r);
      await invalidateClients(queryClient);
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

  const preview = canImport(mapping) ? dryRun.data : undefined;
  const ready = preview?.summary.valid ?? 0;

  return (
    <>
      <PageHeader
        title="Import clients"
        description="Bring clients over from a spreadsheet or another invoicing app. Nothing is saved until you choose Import."
        actions={
          <Link to="/clients" className={buttonVariants({ variant: 'ghost' })}>
            <ArrowLeft className="size-3.5" aria-hidden />
            Clients
          </Link>
        }
      />
      <PageBody className="grid max-w-5xl gap-8">
        <Steps current={step} />

        {step === 'upload' && <Upload onFile={(f) => upload.mutate(f)} busy={upload.isPending} error={upload.error} />}

        {step === 'map' && first && (
          <>
            <section className="grid gap-3">
              <div className="flex flex-wrap items-baseline justify-between gap-2">
                <h2 className="text-[15px] font-semibold">Match columns to client fields</h2>
                <p className="text-[13px] text-ink-muted">
                  {file?.name}: {first.headers.length} columns, {first.summary.total}{' '}
                  {first.summary.total === 1 ? 'row' : 'rows'},{' '}
                  {first.delimiter === 'tab' ? 'tab' : `“${first.delimiter}”`} separated
                </p>
              </div>
              <p className="max-w-prose text-[13px] text-ink-muted">
                We matched what we could from the column names. Check each field; columns you don't pick are left out.
              </p>
              <MappingTable first={first} mapping={mapping} onChange={setMapping} />
              {unusedColumns(first.headers, mapping).length > 0 && (
                <p className="text-[12px] text-ink-muted">
                  Not imported: {unusedColumns(first.headers, mapping).join(', ')}
                </p>
              )}
            </section>

            <section className="grid gap-3">
              <h2 className="text-[15px] font-semibold">Check the rows</h2>
              {!canImport(mapping) ? (
                <p className="text-[13px] text-ink-muted">
                  Choose the column that holds the client's name to continue.
                </p>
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
              <div className="flex flex-wrap items-center gap-2">
                <Button
                  variant="primary"
                  disabled={!preview || ready === 0 || dryRun.isFetching || commit.isPending}
                  onClick={() => commit.mutate()}
                >
                  {commit.isPending ? 'Importing…' : `Import ${ready} ${ready === 1 ? 'client' : 'clients'}`}
                </Button>
                <Button variant="ghost" onClick={startOver}>
                  Choose another file
                </Button>
                {preview && ready > 0 && preview.summary.total > ready && (
                  <span className="text-[13px] text-ink-muted">
                    {preview.summary.total - ready} {preview.summary.total - ready === 1 ? 'row' : 'rows'} will be
                    skipped.
                  </span>
                )}
              </div>
            </div>
          </>
        )}

        {step === 'done' && result && <Done result={result} onAgain={startOver} />}
      </PageBody>
    </>
  );
}

const STEPS: { key: Step; label: string }[] = [
  { key: 'upload', label: 'Upload a CSV file' },
  { key: 'map', label: 'Match columns and check rows' },
  { key: 'done', label: 'Import' },
];

function Steps({ current }: { current: Step }) {
  const at = STEPS.findIndex((s) => s.key === current);
  return (
    <ol className="flex flex-wrap gap-x-6 gap-y-2 text-[13px]">
      {STEPS.map((s, i) => (
        <li
          key={s.key}
          aria-current={i === at ? 'step' : undefined}
          className={cn('flex items-center gap-2', i === at ? 'font-medium text-ink' : 'text-ink-muted')}
        >
          <span
            className={cn(
              'grid size-5 place-items-center rounded-full border text-[11px]',
              i < at ? 'border-accent bg-accent text-accent-ink' : i === at ? 'border-ink' : 'border-line-strong',
            )}
          >
            {i < at ? <Check className="size-3" aria-hidden /> : i + 1}
          </span>
          {s.label}
        </li>
      ))}
    </ol>
  );
}

function Upload({ onFile, busy, error }: { onFile: (f: File) => void; busy: boolean; error: unknown }) {
  const id = useId();
  const [over, setOver] = useState(false);
  return (
    <section className="grid gap-4">
      <label
        htmlFor={id}
        onDragOver={(e) => {
          e.preventDefault();
          setOver(true);
        }}
        onDragLeave={() => setOver(false)}
        onDrop={(e) => {
          e.preventDefault();
          setOver(false);
          const f = e.dataTransfer.files[0];
          if (f) onFile(f);
        }}
        className={cn(
          'grid cursor-pointer justify-items-center gap-2 rounded-lg border border-dashed px-6 py-12 text-center transition-colors',
          over ? 'border-accent bg-accent-soft' : 'border-line-strong bg-panel hover:border-accent',
        )}
      >
        {busy ? (
          <LoaderCircle className="size-6 animate-spin text-ink-muted" aria-hidden />
        ) : (
          <FileUp className="size-6 text-ink-muted" strokeWidth={1.5} aria-hidden />
        )}
        <span className="text-[14px] font-medium">
          {busy ? 'Reading the file…' : 'Drop a CSV file here, or choose one'}
        </span>
        <span className="text-[12px] text-ink-muted">Up to 2 MB and 5,000 rows, with a header row.</span>
        <input
          id={id}
          type="file"
          accept=".csv,.tsv,.txt,text/csv"
          className="sr-only"
          disabled={busy}
          onChange={(e) => {
            const f = e.target.files?.[0];
            if (f) onFile(f);
            e.target.value = '';
          }}
        />
      </label>
      {error != null && <FormError>{errorMessage(error)}</FormError>}
      <div className="max-w-prose text-[13px] text-ink-muted">
        <p>
          Export your client list as CSV from your spreadsheet or invoicing app. Commas, semicolons and tabs all work.
          The first row should name the columns, for example <em>Company</em>, <em>Email</em>, <em>Country</em> and{' '}
          <em>VAT</em>. Rows with the same name and email as a client you already have are skipped.
        </p>
      </div>
    </section>
  );
}

function MappingTable({
  first,
  mapping,
  onChange,
}: {
  first: ClientImportPreviewOutputBody;
  mapping: ClientImportMapping;
  onChange: (m: ClientImportMapping) => void;
}) {
  const example = (col: number | undefined) => {
    if (col == null) return '';
    return first.sampleRows.map((r) => r[col]).find((v) => v) ?? '';
  };
  return (
    <div className="overflow-x-auto rounded-lg border border-line bg-panel">
      <Table>
        <thead>
          <tr>
            <Th className="w-48">Client field</Th>
            <Th className="w-64">Column in your file</Th>
            <Th>Example from the file</Th>
          </tr>
        </thead>
        <tbody>
          {IMPORT_FIELDS.map(({ field, label, help }) => {
            const col = mapping[field];
            return (
              <tr key={field}>
                <Td>
                  <div className="font-medium">{label}</div>
                  {help && <div className="text-[12px] text-ink-muted">{help}</div>}
                </Td>
                <Td>
                  <Select
                    aria-label={`Column for ${label}`}
                    value={col == null ? '' : String(col)}
                    onChange={(e) =>
                      onChange(assignColumn(mapping, field, e.target.value === '' ? null : Number(e.target.value)))
                    }
                    aria-invalid={field === 'name' && col == null}
                  >
                    <option value="">{field === 'name' ? 'Choose a column' : "Don't import"}</option>
                    {first.headers.map((h, i) => (
                      // Headers can repeat, so the position is the key.
                      // biome-ignore lint/suspicious/noArrayIndexKey: columns are identified by position
                      <option key={i} value={i}>
                        {h}
                      </option>
                    ))}
                  </Select>
                </Td>
                <Td className="max-w-xs truncate text-ink-muted" title={example(col)}>
                  {example(col) || (col == null ? '' : 'Empty in the first rows')}
                </Td>
              </tr>
            );
          })}
        </tbody>
      </Table>
    </div>
  );
}

function DryRun({ preview, stale }: { preview: ClientImportPreviewOutputBody; stale: boolean }) {
  const s = preview.summary;
  return (
    <div className={cn('grid gap-3', stale && 'opacity-60')}>
      <p className="text-[13px]">
        <strong className="font-semibold">{s.valid}</strong> of {s.total} {s.total === 1 ? 'row is' : 'rows are'} ready
        to import.
        {s.invalid > 0 && ` ${s.invalid} ${s.invalid === 1 ? 'has' : 'have'} problems to fix in the file.`}
        {s.duplicates > 0 && ` ${s.duplicates} ${s.duplicates === 1 ? 'is a duplicate' : 'are duplicates'}.`}
      </p>
      <RowsTable rows={preview.rows} />
      {(preview.truncated || preview.rows.length < s.total) && (
        <p className="text-[12px] text-ink-muted">
          Showing the first rows and {preview.truncated ? 'the first 500 rows' : 'every row'} that won't be imported.
        </p>
      )}
    </div>
  );
}

function RowsTable({ rows }: { rows: ClientImportRow[] }) {
  return (
    <div className="max-h-[420px] overflow-auto rounded-lg border border-line bg-panel">
      <Table>
        <thead className="sticky top-0 bg-panel">
          <tr>
            <Th className="w-14 text-right">Row</Th>
            <Th>Name</Th>
            <Th>Email</Th>
            <Th>Country</Th>
            <Th>Result</Th>
          </tr>
        </thead>
        <tbody>
          {rows.map((r) => (
            <tr key={r.row}>
              <Td className="text-right text-ink-muted">{r.row}</Td>
              <Td className="font-medium">{r.client.name || <span className="text-ink-muted">—</span>}</Td>
              <Td>{r.client.email || <span className="text-ink-muted">—</span>}</Td>
              <Td>{r.client.country ? countryName(r.client.country) : <span className="text-ink-muted">—</span>}</Td>
              <Td>
                <RowStatus row={r} />
              </Td>
            </tr>
          ))}
        </tbody>
      </Table>
    </div>
  );
}

function RowStatus({ row }: { row: ClientImportRow }): ReactNode {
  if (row.status === 'ok') return <Badge tone="accent">Ready</Badge>;
  return (
    <div className="grid justify-items-start gap-1">
      <Badge tone={row.status === 'duplicate' ? 'warn' : 'danger'}>
        {row.status === 'duplicate' ? 'Duplicate, skipped' : 'Needs fixing'}
      </Badge>
      <ul className="text-[12px] text-ink-muted">
        {row.errors.map((e) => (
          <li key={`${e.field}:${e.message}`}>{e.message}</li>
        ))}
      </ul>
    </div>
  );
}

function Done({ result, onAgain }: { result: ClientImportCommitOutputBody; onAgain: () => void }) {
  const skipped = result.duplicates + result.invalid;
  return (
    <section className="grid gap-4">
      <div className="grid gap-1">
        <h2 className="text-[18px] font-semibold">
          {result.imported === 0
            ? 'No clients were imported'
            : `Imported ${result.imported} ${result.imported === 1 ? 'client' : 'clients'}`}
        </h2>
        <p className="text-[13px] text-ink-muted">
          {skipped === 0
            ? 'Every row in the file was added.'
            : `${skipped} ${skipped === 1 ? 'row was' : 'rows were'} skipped: ${result.duplicates} duplicate${
                result.duplicates === 1 ? '' : 's'
              } and ${result.invalid} with problems. Fix those rows in the file and import it again; clients already added are skipped as duplicates.`}
        </p>
      </div>
      {result.skipped.length > 0 && <RowsTable rows={result.skipped} />}
      <div className="flex gap-2">
        <Link to="/clients" className={buttonVariants({ variant: 'primary' })}>
          View clients
        </Link>
        <Button variant="ghost" onClick={onAgain}>
          Import another file
        </Button>
      </div>
    </section>
  );
}
