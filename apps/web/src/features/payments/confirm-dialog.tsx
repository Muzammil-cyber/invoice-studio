import { LoaderCircle } from 'lucide-react';
import type { ReactNode } from 'react';
import { Button } from '@/components/ui/controls';
import { FormError } from '@/components/ui/form';
import { Dialog } from '@/components/ui/page';

/** Asks before a change that moves money around. */
export function ConfirmDialog({
  open,
  title,
  children,
  confirmLabel,
  danger,
  pending,
  error,
  disabled,
  onConfirm,
  onClose,
}: {
  open: boolean;
  title: string;
  children: ReactNode;
  confirmLabel: string;
  danger?: boolean;
  pending?: boolean;
  error?: string | null;
  disabled?: boolean;
  onConfirm: () => void;
  onClose: () => void;
}) {
  return (
    <Dialog
      open={open}
      onClose={onClose}
      title={title}
      footer={
        <>
          <Button onClick={onClose}>Cancel</Button>
          <Button
            variant="primary"
            className={danger ? 'bg-danger hover:bg-danger/90' : undefined}
            disabled={pending || disabled}
            onClick={onConfirm}
          >
            {pending && <LoaderCircle className="size-3.5 animate-spin" aria-hidden />}
            {confirmLabel}
          </Button>
        </>
      }
    >
      <div className="grid gap-3 text-[13px]">
        {children}
        <FormError>{error}</FormError>
      </div>
    </Dialog>
  );
}
