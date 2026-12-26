import { ArrowDown, ArrowUp, Plus, X } from 'lucide-react';
import { type KeyboardEvent, useRef } from 'react';
import { Button } from '@/components/ui/controls';
import { TextInput } from '@/components/ui/form';
import { cn } from '@/lib/cn';
import { emptyLine, type LineState, move, patch, removeLine } from './form-state';

/**
 * Line items. Enter on a row's last field adds a row below; Alt+↑ and Alt+↓ move
 * the row. Amounts come from the server's last save, by row key.
 */
export function LineItemsEditor({
  lines,
  onChange,
  amounts,
  errors,
}: {
  lines: LineState[];
  onChange: (lines: LineState[]) => void;
  amounts: Record<string, string>;
  errors: Record<string, string>;
}) {
  const listRef = useRef<HTMLOListElement>(null);

  const focusRow = (key: string, field = 'description') => {
    requestAnimationFrame(() => {
      listRef.current?.querySelector<HTMLInputElement>(`[data-row="${key}"][data-field="${field}"]`)?.focus();
    });
  };

  const addAfter = (index: number) => {
    const line = emptyLine();
    const next = lines.slice();
    next.splice(index + 1, 0, line);
    onChange(next);
    focusRow(line.key);
  };

  const onKeyDown = (e: KeyboardEvent<HTMLInputElement>, index: number, key: string) => {
    if (e.altKey && (e.key === 'ArrowUp' || e.key === 'ArrowDown')) {
      e.preventDefault();
      const field = e.currentTarget.dataset.field;
      onChange(move(lines, index, e.key === 'ArrowUp' ? -1 : 1));
      focusRow(key, field);
    } else if (e.key === 'Enter' && e.currentTarget.dataset.field === 'unitPrice') {
      e.preventDefault();
      addAfter(index);
    }
  };

  return (
    <div className="grid gap-2">
      <div
        aria-hidden
        className="grid grid-cols-[minmax(0,1fr)_64px_64px_96px_88px_64px] gap-2 px-1 text-[12px] text-ink-muted"
      >
        <span>Description</span>
        <span className="text-right">Qty</span>
        <span>Unit</span>
        <span className="text-right">Rate</span>
        <span className="text-right">Amount</span>
        <span />
      </div>
      <ol ref={listRef} className="grid gap-2" aria-label="Line items">
        {lines.map((l, i) => {
          const err = (f: string) => errors[`lines.${l.key}.${f}`];
          const rowErrors = ['description', 'quantity', 'unitPrice', 'unit', 'details'].map(err).filter(Boolean);
          const n = i + 1;
          const input = (field: keyof LineState, label: string, className?: string, placeholder?: string) => (
            <TextInput
              aria-label={`${label}, line ${n}`}
              aria-invalid={!!err(field)}
              data-row={l.key}
              data-field={field}
              value={l[field]}
              placeholder={placeholder}
              onChange={(e) => onChange(patch(lines, l.key, { [field]: e.target.value }))}
              onKeyDown={(e) => onKeyDown(e, i, l.key)}
              className={className}
            />
          );
          return (
            <li key={l.key} className="grid gap-1 rounded-md border border-line bg-panel p-1.5">
              <div className="grid grid-cols-[minmax(0,1fr)_64px_64px_96px_88px_64px] items-center gap-2">
                {input('description', 'Description', undefined, 'What you did or sold')}
                {input('quantity', 'Quantity', 'text-right', '1')}
                {input('unit', 'Unit', undefined, 'hrs')}
                {input('unitPrice', 'Rate', 'text-right', '0.00')}
                <span className="truncate text-right text-[13px] tabular-nums">{amounts[l.key] ?? '—'}</span>
                <span className="flex justify-end">
                  <Button
                    variant="ghost"
                    size="icon"
                    aria-label={`Move line ${n} up`}
                    title="Move up (Alt+↑)"
                    disabled={i === 0}
                    onClick={() => onChange(move(lines, i, -1))}
                  >
                    <ArrowUp className="size-3.5" />
                  </Button>
                  <Button
                    variant="ghost"
                    size="icon"
                    aria-label={`Move line ${n} down`}
                    title="Move down (Alt+↓)"
                    disabled={i === lines.length - 1}
                    onClick={() => onChange(move(lines, i, 1))}
                  >
                    <ArrowDown className="size-3.5" />
                  </Button>
                </span>
              </div>
              <div className="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-2">
                {input(
                  'details',
                  'Details',
                  'h-7 border-transparent bg-transparent text-ink-muted',
                  'Details (optional)',
                )}
                <Button
                  variant="ghost"
                  size="sm"
                  aria-label={`Remove line ${n}`}
                  onClick={() => onChange(removeLine(lines, l.key))}
                  className={cn(lines.length === 1 && !l.description && 'invisible')}
                >
                  <X className="size-3.5" /> Remove
                </Button>
              </div>
              {rowErrors.length > 0 && (
                <p className="px-1 text-[12px] text-danger">
                  Line {n}: {rowErrors.join('; ')}
                </p>
              )}
            </li>
          );
        })}
      </ol>
      <div>
        <Button size="sm" onClick={() => addAfter(lines.length - 1)}>
          <Plus className="size-3.5" /> Add line
        </Button>
        <span className="ml-3 text-[12px] text-ink-muted">Enter in a rate adds a line; Alt+↑/↓ moves it.</span>
      </div>
    </div>
  );
}
