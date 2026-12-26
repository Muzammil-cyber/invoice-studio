import {
  type AILineText,
  type AIReviewItemSeverity,
  useDraftAIFollowUp,
  useReviewAIInvoice,
  useWriteAIInvoiceLines,
} from '@invoice-studio/api-client';
import { Check, ClipboardCopy, ListChecks, MessageSquareText, Sparkles } from 'lucide-react';
import { useState } from 'react';
import { Button, Segmented } from '@/components/ui/controls';
import { FormError, FormField, TextArea, TextInput } from '@/components/ui/form';
import { Badge, Dialog } from '@/components/ui/page';
import { unwrap } from '@/lib/api';
import { aiErrorMessage, useAIFeature } from './use-ai';

type Line = { key: string; description: string; details: string; quantity: string; unit: string; unitPrice: string };

/** Applies proposed wording to lines by position, keeping every figure. */
export function applyWording<T extends Line>(lines: T[], proposed: AILineText[]): T[] {
  return lines.map((l, i) => {
    const p = proposed[i];
    return p ? { ...l, description: p.description, details: p.details } : l;
  });
}

/**
 * "Write descriptions from notes" in the invoice editor. The AI only writes
 * descriptions and details; quantities, units and prices are locked and the
 * server rejects any result that changes them.
 */
export function WriteLinesButton<T extends Line>({
  invoiceId,
  currency,
  lines,
  onApply,
}: {
  invoiceId: string;
  currency: string;
  lines: T[];
  onApply: (lines: T[]) => void;
}) {
  const feature = useAIFeature('invoice_writing');
  const [open, setOpen] = useState(false);
  const [notes, setNotes] = useState('');
  const write = useWriteAIInvoiceLines();
  const result = write.data ? unwrap(write.data) : undefined;
  if (!feature.available) return null;
  const usable = lines.filter((l) => l.quantity.trim() !== '' && l.unitPrice.trim() !== '');

  const close = () => {
    setOpen(false);
    write.reset();
  };

  return (
    <>
      <Button size="sm" onClick={() => setOpen(true)}>
        <Sparkles className="size-3.5" /> Write descriptions from notes
      </Button>
      <Dialog
        open={open}
        onClose={close}
        title="Write descriptions from notes"
        className="max-w-2xl"
        footer={
          <>
            <Button onClick={close}>Cancel</Button>
            {result ? (
              <Button
                variant="primary"
                onClick={() => {
                  onApply(applyWording(lines, result.lines));
                  close();
                }}
              >
                Use these descriptions
              </Button>
            ) : (
              <Button
                variant="primary"
                disabled={write.isPending || notes.trim().length < 3 || usable.length !== lines.length}
                onClick={() =>
                  write.mutate({
                    data: {
                      invoiceId,
                      currency,
                      notes,
                      lines: lines.map((l) => ({
                        description: l.description,
                        details: l.details,
                        quantity: l.quantity,
                        unit: l.unit,
                        unitPrice: l.unitPrice,
                      })),
                    },
                  })
                }
              >
                {write.isPending ? 'Writing…' : 'Write descriptions'}
              </Button>
            )}
          </>
        }
      >
        <div className="grid gap-3">
          <p className="text-[13px] text-ink-muted">
            AI rewrites the description and details of each line from your notes. Quantities, units and rates stay
            exactly as they are.
          </p>
          {usable.length !== lines.length && (
            <FormError>Give every line a quantity and a rate first, or remove empty lines.</FormError>
          )}
          <FormField label="Your notes" help="Rough is fine: what you did, for which period, any references.">
            <TextArea value={notes} onChange={(e) => setNotes(e.target.value)} rows={4} maxLength={4000} />
          </FormField>
          {write.isError && <FormError>{aiErrorMessage(write.error)}</FormError>}
          {result && (
            <ol className="grid gap-2 text-[13px]" aria-label="Proposed descriptions">
              {result.lines.map((l, i) => (
                // biome-ignore lint/suspicious/noArrayIndexKey: one row per line, in order
                <li key={i} className="rounded-md border border-line p-2">
                  <div className="font-medium">{l.description}</div>
                  {l.details && <div className="whitespace-pre-line text-ink-muted">{l.details}</div>}
                  <div className="mt-1 text-[12px] text-ink-muted tabular-nums">
                    {l.quantity} {l.unit} × {l.unitPrice} (unchanged)
                  </div>
                </li>
              ))}
            </ol>
          )}
        </div>
      </Dialog>
    </>
  );
}

const severityTone: Record<AIReviewItemSeverity, 'danger' | 'warn' | 'neutral'> = {
  problem: 'danger',
  warning: 'warn',
  tip: 'neutral',
};

/**
 * "Review this draft": the app's own checks plus AI wording suggestions.
 * Nothing on the invoice changes unless the owner applies a suggestion.
 */
export function ReviewDraftButton({
  invoiceId,
  beforeReview,
  onApplySuggestion,
}: {
  invoiceId: string;
  /** Saves pending edits so the review sees them. */
  beforeReview: () => Promise<unknown>;
  onApplySuggestion: (lineIndex: number, description: string) => void;
}) {
  const feature = useAIFeature('invoice_review');
  const [open, setOpen] = useState(false);
  const [applied, setApplied] = useState<number[]>([]);
  const review = useReviewAIInvoice();
  const result = review.data ? unwrap(review.data) : undefined;
  if (!feature.available) return null;

  async function start() {
    setOpen(true);
    setApplied([]);
    await beforeReview();
    review.mutate({ id: invoiceId });
  }

  return (
    <>
      <Button onClick={() => void start()}>
        <ListChecks className="size-3.5" /> Review draft
      </Button>
      <Dialog
        open={open}
        onClose={() => setOpen(false)}
        title="Review this draft"
        className="max-w-2xl"
        footer={<Button onClick={() => setOpen(false)}>Close</Button>}
      >
        <div className="grid gap-3 text-[13px]">
          {review.isPending && <p className="text-ink-muted">Reviewing…</p>}
          {review.isError && <FormError>{aiErrorMessage(review.error)}</FormError>}
          {result && (
            <>
              <p>{result.summary}</p>
              {result.aiError && (
                <p className="text-[12px] text-warn">
                  The AI part didn't run: {result.aiError} The app's checks below still apply.
                </p>
              )}
              {result.items.length > 0 && (
                <ul className="grid gap-2" aria-label="Review findings">
                  {result.items.map((it) => (
                    <li key={`${it.field}${it.message}`} className="flex items-start gap-2">
                      <Badge tone={severityTone[it.severity]}>{it.severity}</Badge>
                      <span>{it.message}</span>
                    </li>
                  ))}
                </ul>
              )}
              {result.suggestions.length > 0 && (
                <div className="grid gap-2">
                  <h3 className="text-[12px] font-semibold">Suggested wording</h3>
                  {result.suggestions.map((s) => (
                    <div key={s.lineIndex} className="grid gap-1 rounded-md border border-line p-2">
                      <div className="text-[12px] text-ink-muted">
                        Line {s.lineIndex + 1}: “{s.current}”
                      </div>
                      <div className="font-medium">{s.suggested}</div>
                      <div className="text-[12px] text-ink-muted">{s.reason}</div>
                      <div>
                        {applied.includes(s.lineIndex) ? (
                          <span className="inline-flex items-center gap-1 text-[12px] text-accent">
                            <Check className="size-3.5" /> Applied
                          </span>
                        ) : (
                          <Button
                            size="sm"
                            onClick={() => {
                              onApplySuggestion(s.lineIndex, s.suggested);
                              setApplied((a) => [...a, s.lineIndex]);
                            }}
                          >
                            Use this wording
                          </Button>
                        )}
                      </div>
                    </div>
                  ))}
                </div>
              )}
            </>
          )}
        </div>
      </Dialog>
    </>
  );
}

/** "Draft a follow-up" on an issued invoice: text to copy. Nothing is sent. */
export function FollowUpButton({ invoiceId, paid }: { invoiceId: string; paid: boolean }) {
  const feature = useAIFeature('follow_ups');
  const [open, setOpen] = useState(false);
  const [kind, setKind] = useState<'reminder' | 'thank_you' | 'confirmation'>(paid ? 'thank_you' : 'reminder');
  const [tone, setTone] = useState<'friendly' | 'neutral' | 'firm'>('friendly');
  const [notes, setNotes] = useState('');
  const [copied, setCopied] = useState(false);
  const draft = useDraftAIFollowUp();
  const result = draft.data ? unwrap(draft.data) : undefined;
  if (!feature.available) return null;

  async function copy() {
    if (!result) return;
    await navigator.clipboard.writeText(`${result.subject}\n\n${result.body}`);
    setCopied(true);
  }

  return (
    <>
      <Button onClick={() => setOpen(true)}>
        <MessageSquareText className="size-3.5" /> Draft a follow-up
      </Button>
      <Dialog
        open={open}
        onClose={() => setOpen(false)}
        title="Draft a follow-up"
        className="max-w-2xl"
        footer={
          <>
            <Button onClick={() => setOpen(false)}>Close</Button>
            <Button
              variant="primary"
              disabled={draft.isPending}
              onClick={() => {
                setCopied(false);
                draft.mutate({ id: invoiceId, data: { kind, tone, notes } });
              }}
            >
              {draft.isPending ? 'Drafting…' : result ? 'Draft again' : 'Draft message'}
            </Button>
          </>
        }
      >
        <div className="grid gap-3">
          <p className="text-[13px] text-ink-muted">
            AI drafts a message from this invoice's figures for you to copy into your email. Nothing is sent.
          </p>
          <div className="flex flex-wrap gap-3">
            <Segmented
              label="Message"
              value={kind}
              onChange={setKind}
              options={[
                { value: 'reminder', label: 'Reminder', disabled: paid },
                { value: 'thank_you', label: 'Thank you' },
                { value: 'confirmation', label: 'Invoice sent' },
              ]}
            />
            <Segmented
              label="Tone"
              value={tone}
              onChange={setTone}
              options={[
                { value: 'friendly', label: 'Friendly' },
                { value: 'neutral', label: 'Neutral' },
                { value: 'firm', label: 'Firm' },
              ]}
            />
          </div>
          <FormField label="Anything to mention (optional)">
            <TextInput value={notes} onChange={(e) => setNotes(e.target.value)} maxLength={1000} />
          </FormField>
          {draft.isError && <FormError>{aiErrorMessage(draft.error)}</FormError>}
          {result && (
            <div className="grid gap-2">
              <FormField label="Subject">
                <TextInput readOnly value={result.subject} />
              </FormField>
              <FormField label="Message">
                <TextArea readOnly value={result.body} rows={8} />
              </FormField>
              <div>
                <Button onClick={() => void copy()}>
                  <ClipboardCopy className="size-3.5" /> {copied ? 'Copied' : 'Copy subject and message'}
                </Button>
              </div>
            </div>
          )}
        </div>
      </Dialog>
    </>
  );
}
