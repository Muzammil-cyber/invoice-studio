import { useState } from 'react';
import { FormField, TextInput } from '@/components/ui/form';
import { ConfirmDialog } from '@/features/payments/confirm-dialog';
import { errorMessage } from '@/lib/api';

/** Asks for a reason, then voids a finance record. */
export function VoidDialog({
  open,
  title,
  description,
  confirmLabel,
  onVoid,
  onClose,
}: {
  open: boolean;
  title: string;
  description: string;
  confirmLabel: string;
  onVoid: (reason: string) => Promise<unknown>;
  onClose: () => void;
}) {
  const [reason, setReason] = useState('');
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<string | null>(null);
  async function confirm() {
    setPending(true);
    setError(null);
    try {
      await onVoid(reason);
      setReason('');
      onClose();
    } catch (e) {
      setError(errorMessage(e));
    } finally {
      setPending(false);
    }
  }
  return (
    <ConfirmDialog
      open={open}
      title={title}
      confirmLabel={confirmLabel}
      danger
      pending={pending}
      error={error}
      onConfirm={confirm}
      onClose={onClose}
    >
      <p>{description}</p>
      <FormField label="Reason" help="Kept with the record">
        <TextInput value={reason} onChange={(e) => setReason(e.target.value)} maxLength={500} />
      </FormField>
    </ConfirmDialog>
  );
}
