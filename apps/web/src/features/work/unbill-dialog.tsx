import { useState } from 'react';
import { Button } from '@/components/ui/controls';
import { FormError } from '@/components/ui/form';
import { Dialog } from '@/components/ui/page';
import { errorMessage } from '@/lib/api';

/** What the server did with the draft's line when something was taken off it. */
export type UnbillLine = 'removed' | 'updated' | 'kept' | 'not_found';

/** A short sentence about the line, for the notice after unbilling. */
export function unbillNotice(line: UnbillLine, what: 'entry' | 'expense'): string {
  switch (line) {
    case 'removed':
      return `Taken off the invoice; its line was removed from the draft.`;
    case 'updated':
      return `Taken off the invoice; the grouped line was recalculated without this ${what}.`;
    case 'kept':
      return `Taken off the invoice; the draft's lines were left as they were.`;
    default:
      return `Taken off the invoice. No matching line was found on the draft, so nothing else changed.`;
  }
}

/**
 * Confirms taking a time entry or expense off its invoice, with the option
 * (on by default) to also remove the line it produced on the draft. On a void
 * invoice there is nothing to edit, so the option isn't offered.
 */
export function UnbillDialog({
  open,
  what,
  draft,
  onClose,
  onConfirm,
}: {
  open: boolean;
  what: 'entry' | 'expense';
  /** Whether the invoice is still a draft. */
  draft: boolean;
  onClose: () => void;
  onConfirm: (removeLine: boolean) => Promise<void>;
}) {
  const [removeLine, setRemoveLine] = useState(true);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string>();
  async function confirm() {
    setBusy(true);
    setError(undefined);
    try {
      await onConfirm(draft && removeLine);
      onClose();
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  }
  const noun = what === 'entry' ? 'time entry' : 'expense';
  return (
    <Dialog
      open={open}
      onClose={onClose}
      title="Take off the invoice"
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button variant="primary" onClick={() => void confirm()} disabled={busy}>
            Take off the invoice
          </Button>
        </>
      }
    >
      <div className="grid gap-3 text-[13px]">
        <p>
          The {noun} becomes unbilled again, so you can put it on another invoice.
          {!draft && ' The invoice is void, so its lines stay as they are.'}
        </p>
        {draft && (
          <label className="flex items-start gap-2">
            <input
              type="checkbox"
              className="mt-0.5"
              checked={removeLine}
              onChange={(e) => setRemoveLine(e.target.checked)}
            />
            <span>
              Also remove its line from the draft
              <span className="block text-[12px] text-ink-muted">
                A grouped line is recalculated from the entries still on it, or removed when none are left.
              </span>
            </span>
          </label>
        )}
        <FormError>{error}</FormError>
      </div>
    </Dialog>
  );
}
