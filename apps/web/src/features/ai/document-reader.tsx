import {
  type AIDocumentTerms,
  type AITermField,
  useExtractAIDocumentTerms,
  useExtractAIDocumentTermsFromPDF,
} from '@invoice-studio/api-client';
import { ClipboardCopy } from 'lucide-react';
import { useState } from 'react';
import { Button, Segmented } from '@/components/ui/controls';
import { FormError, FormField, TextArea } from '@/components/ui/form';
import { Badge } from '@/components/ui/page';
import { unwrap } from '@/lib/api';
import { aiErrorMessage } from './use-ai';

type Row = { label: string; field: AITermField };

/** The proposed terms as labelled rows, in reading order. */
export function termRows(t: AIDocumentTerms): Row[] {
  const rows: Row[] = [
    ...t.parties.map((p, i) => ({ label: `Party ${i + 1}`, field: p })),
    { label: 'Rate', field: t.rate },
    { label: 'Rate amount', field: t.rateAmount },
    { label: 'Rate per', field: t.rateUnit },
    { label: 'Currency', field: t.currency },
    { label: 'Payment terms (days)', field: t.paymentTermsDays },
    { label: 'Start date', field: t.startDate },
    { label: 'End date', field: t.endDate },
    { label: 'Billing frequency', field: t.billingFrequency },
    ...t.notes.map((n, i) => ({ label: `Note ${i + 1}`, field: n })),
  ];
  return rows.filter((r) => r.field.value !== '');
}

/** Plain-text summary of confirmed terms, for copying elsewhere. */
export function termsText(rows: Row[]): string {
  return rows.map((r) => `${r.label}: ${r.field.value}`).join('\n');
}

/**
 * Document understanding (text only). The owner pastes text or uploads a
 * digital PDF; AI proposes terms, each with the passage it came from. Nothing
 * is saved: the owner checks the terms and copies what they want.
 */
export function DocumentReader() {
  const [source, setSource] = useState<'text' | 'pdf'>('text');
  const [text, setText] = useState('');
  const [file, setFile] = useState<File>();
  const [copied, setCopied] = useState(false);
  const fromText = useExtractAIDocumentTerms();
  const fromPDF = useExtractAIDocumentTermsFromPDF();
  const active = source === 'text' ? fromText : fromPDF;
  const terms = active.data ? unwrap(active.data) : undefined;
  const rows = terms ? termRows(terms) : [];

  function read() {
    setCopied(false);
    if (source === 'text') fromText.mutate({ data: { text } });
    else if (file) fromPDF.mutate({ data: { file } });
  }

  return (
    <div className="grid max-w-3xl gap-5">
      <p className="text-[13px] text-ink-muted">
        Paste a contract, statement of work or proposal, or upload it as a PDF. AI proposes the billing terms and shows
        the passage each one came from, so you can check it. Scanned documents and images aren't supported. Nothing is
        saved.
      </p>
      <Segmented
        label="Document source"
        value={source}
        onChange={setSource}
        options={[
          { value: 'text', label: 'Paste text' },
          { value: 'pdf', label: 'Upload PDF' },
        ]}
      />
      {source === 'text' ? (
        <FormField label="Document text">
          <TextArea value={text} onChange={(e) => setText(e.target.value)} rows={10} maxLength={200000} />
        </FormField>
      ) : (
        <FormField label="PDF file" help="A digital PDF (one you can select text in), at most 10 MB and 50 pages.">
          <input
            type="file"
            accept="application/pdf,.pdf"
            className="text-[13px]"
            onChange={(e) => setFile(e.target.files?.[0])}
          />
        </FormField>
      )}
      <div>
        <Button
          variant="primary"
          onClick={read}
          disabled={active.isPending || (source === 'text' ? text.trim().length < 20 : !file)}
        >
          {active.isPending ? 'Reading…' : 'Read terms'}
        </Button>
      </div>
      {active.isError && <FormError>{aiErrorMessage(active.error)}</FormError>}
      {terms && (
        <section className="grid gap-3" aria-label="Proposed terms">
          <h2 className="text-[14px] font-semibold">Proposed terms</h2>
          {terms.warnings.length > 0 && (
            <ul className="grid gap-1 rounded-md bg-warn-soft px-3 py-2 text-[13px] text-warn">
              {terms.warnings.map((w) => (
                <li key={w}>{w}</li>
              ))}
            </ul>
          )}
          {rows.length === 0 ? (
            <p className="text-[13px] text-ink-muted">No billing terms were found in this document.</p>
          ) : (
            <dl className="grid gap-3 text-[13px]">
              {rows.map((r) => (
                <div key={r.label} className="grid gap-1 rounded-md border border-line p-3">
                  <dt className="text-[12px] text-ink-muted">{r.label}</dt>
                  <dd className="font-medium">{r.field.value}</dd>
                  {r.field.excerpt && (
                    <dd className="flex items-start gap-2 text-[12px] text-ink-muted">
                      <blockquote className="border-l-2 border-line pl-2 italic">{r.field.excerpt}</blockquote>
                      {!r.field.excerptVerified && <Badge tone="warn">Not found in the document</Badge>}
                    </dd>
                  )}
                </div>
              ))}
            </dl>
          )}
          {rows.length > 0 && (
            <div>
              <Button
                onClick={() => {
                  void navigator.clipboard.writeText(termsText(rows));
                  setCopied(true);
                }}
              >
                <ClipboardCopy className="size-3.5" /> {copied ? 'Copied' : 'Copy terms'}
              </Button>
            </div>
          )}
        </section>
      )}
    </div>
  );
}
