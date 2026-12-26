import {
  type AICategorySuggestion,
  useApplyAIExpenseCategories,
  useSuggestAIExpenseCategories,
} from '@invoice-studio/api-client';
import { Check, Tags } from 'lucide-react';
import { useEffect, useRef, useState } from 'react';
import { Button, Select } from '@/components/ui/controls';
import { FormError } from '@/components/ui/form';
import { Badge, Dialog } from '@/components/ui/page';
import { Table, Td, Th } from '@/components/ui/table';
import { useInvalidateWork } from '@/features/work/shared';
import { unwrap } from '@/lib/api';
import { formatDate, formatMoney } from '@/lib/format';
import { aiErrorMessage, useAIFeature } from './use-ai';

/** Rows ticked by default: a confident suggestion of a category already in use. */
export function preselected(s: AICategorySuggestion[]): Record<string, boolean> {
  return Object.fromEntries(
    s.filter((x) => x.category && !x.isNew && x.confidence !== 'low').map((x) => [x.expenseId, true]),
  );
}

/**
 * "Categorize with AI" on the expenses page. AI suggests a category for the
 * newest uncategorized expenses; the owner reviews each row and applies one
 * row or the selected rows. Only the category changes: amounts, dates and
 * currencies are shown read-only and never sent back.
 */
export function CategorizeExpensesButton() {
  const feature = useAIFeature('expense_categorization');
  const [open, setOpen] = useState(false);
  if (!feature.available) return null;
  return (
    <>
      <Button onClick={() => setOpen(true)}>
        <Tags className="size-3.5" aria-hidden /> Categorize with AI
      </Button>
      {open && <CategorizeDialog onClose={() => setOpen(false)} />}
    </>
  );
}

function CategorizeDialog({ onClose }: { onClose: () => void }) {
  const suggest = useSuggestAIExpenseCategories();
  const apply = useApplyAIExpenseCategories();
  const invalidate = useInvalidateWork();
  const result = suggest.data ? unwrap(suggest.data) : undefined;
  const [selected, setSelected] = useState<Record<string, boolean>>({});
  const [chosen, setChosen] = useState<Record<string, string>>({});
  const [applied, setApplied] = useState<Record<string, string>>({});
  const started = useRef(false);
  const { mutate } = suggest;

  // Ask once when the dialog opens (the ref keeps development double-renders from asking twice).
  useEffect(() => {
    if (started.current) return;
    started.current = true;
    mutate({ data: {} }, { onSuccess: (res) => setSelected(preselected(unwrap(res).suggestions)) });
  }, [mutate]);

  const rows = result?.suggestions ?? [];
  const categoryOf = (s: AICategorySuggestion) => chosen[s.expenseId] ?? s.category;
  const pending = rows.filter((s) => selected[s.expenseId] && categoryOf(s) && !applied[s.expenseId]);

  function save(items: AICategorySuggestion[]) {
    apply.mutate(
      { data: { items: items.map((s) => ({ expenseId: s.expenseId, category: categoryOf(s) })) } },
      {
        onSuccess: async () => {
          setApplied((a) => ({ ...a, ...Object.fromEntries(items.map((s) => [s.expenseId, categoryOf(s)])) }));
          await invalidate();
        },
      },
    );
  }

  return (
    <Dialog
      open
      onClose={onClose}
      title="Categorize expenses"
      className="max-w-5xl"
      footer={
        <>
          <Button onClick={onClose}>Close</Button>
          <Button variant="primary" disabled={pending.length === 0 || apply.isPending} onClick={() => save(pending)}>
            {apply.isPending ? 'Applying…' : `Apply selected (${pending.length})`}
          </Button>
        </>
      }
    >
      <div className="grid gap-4">
        <p className="text-[13px] text-ink-muted">
          AI suggests a category for your newest uncategorized expenses from the vendor and description, using your
          existing categories where one fits. Check each row; nothing changes until you apply it. Amounts, dates and
          currencies are never changed.
        </p>
        {suggest.isPending && <p className="text-[13px] text-ink-muted">Reading your expenses…</p>}
        {suggest.isError && <FormError>{aiErrorMessage(suggest.error)}</FormError>}
        {result && result.warnings.length > 0 && (
          <ul className="grid gap-1 rounded-md bg-warn-soft px-3 py-2 text-[13px] text-warn">
            {result.warnings.map((w) => (
              <li key={w}>{w}</li>
            ))}
          </ul>
        )}
        {result && rows.length === 0 && (
          <p className="text-[13px] text-ink-muted">Every expense already has a category.</p>
        )}
        {rows.length > 0 && (
          <div className="overflow-x-auto rounded-lg border border-line">
            <Table aria-label="Suggested categories">
              <thead>
                <tr>
                  <Th className="w-8">
                    <span className="sr-only">Apply</span>
                  </Th>
                  <Th>Date</Th>
                  <Th>Paid to</Th>
                  <Th className="text-right">Amount</Th>
                  <Th>Suggested category</Th>
                  <Th>Why</Th>
                  <Th>
                    <span className="sr-only">Action</span>
                  </Th>
                </tr>
              </thead>
              <tbody>
                {rows.map((s) => {
                  const label = s.vendor || s.description || 'Expense';
                  const cat = categoryOf(s);
                  const isNew = cat !== '' && !result?.categories.includes(cat);
                  const done = applied[s.expenseId];
                  return (
                    <tr key={s.expenseId}>
                      <Td>
                        <input
                          type="checkbox"
                          aria-label={`Apply a category to ${label}`}
                          checked={!!selected[s.expenseId] && !done}
                          disabled={!cat || !!done}
                          onChange={(e) => setSelected((x) => ({ ...x, [s.expenseId]: e.target.checked }))}
                        />
                      </Td>
                      <Td className="whitespace-nowrap">{formatDate(s.date)}</Td>
                      <Td>
                        <div className="font-medium">{label}</div>
                        {s.vendor && s.description && <div className="text-[12px] text-ink-muted">{s.description}</div>}
                      </Td>
                      <Td className="text-right tabular-nums">{formatMoney(s.amount, s.currency)}</Td>
                      <Td>
                        <div className="flex items-center gap-2">
                          <Select
                            aria-label={`Category for ${label}`}
                            value={cat}
                            disabled={!!done}
                            onChange={(e) => setChosen((x) => ({ ...x, [s.expenseId]: e.target.value }))}
                          >
                            <option value="">No suggestion</option>
                            {s.isNew && s.category && <option value={s.category}>{s.category} (new)</option>}
                            {(result?.categories ?? []).map((c) => (
                              <option key={c} value={c}>
                                {c}
                              </option>
                            ))}
                          </Select>
                          {isNew && <Badge tone="warn">New category</Badge>}
                        </div>
                      </Td>
                      <Td className="max-w-64 text-[12px] text-ink-muted">
                        {s.reason}
                        {s.confidence === 'low' && s.category && <div>Low confidence</div>}
                      </Td>
                      <Td className="whitespace-nowrap">
                        {done ? (
                          <span className="inline-flex items-center gap-1 text-[12px] text-accent">
                            <Check className="size-3.5" aria-hidden /> Applied
                          </span>
                        ) : (
                          <Button
                            size="sm"
                            disabled={!cat || apply.isPending}
                            onClick={() => save([s])}
                            aria-label={`Apply ${cat || 'category'} to ${label}`}
                          >
                            Apply
                          </Button>
                        )}
                      </Td>
                    </tr>
                  );
                })}
              </tbody>
            </Table>
          </div>
        )}
        {apply.isError && <FormError>{aiErrorMessage(apply.error)}</FormError>}
      </div>
    </Dialog>
  );
}
