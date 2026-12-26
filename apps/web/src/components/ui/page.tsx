import { type ReactNode, useEffect, useRef } from 'react';
import { cn } from '@/lib/cn';

/** Page title row with optional description and actions on the right. */
export function PageHeader({
  title,
  description,
  actions,
}: {
  title: ReactNode;
  description?: ReactNode;
  actions?: ReactNode;
}) {
  return (
    <header className="flex flex-wrap items-end justify-between gap-4 border-b border-line px-8 pt-8 pb-5">
      <div className="min-w-0">
        <h1 className="text-[22px] font-semibold">{title}</h1>
        {description && <p className="mt-1 max-w-prose text-[13px] text-ink-muted">{description}</p>}
      </div>
      {actions && <div className="flex items-center gap-2">{actions}</div>}
    </header>
  );
}

/** The scrolling body of a page, below its header. */
export function PageBody({ className, children }: { className?: string; children: ReactNode }) {
  return <div className={cn('px-8 py-6', className)}>{children}</div>;
}

/** Shown when a list has nothing in it yet: says what goes here and how to add it. */
export function EmptyState({ title, children, action }: { title: string; children?: ReactNode; action?: ReactNode }) {
  return (
    <div className="grid justify-items-start gap-2 rounded-lg border border-dashed border-line-strong px-6 py-10">
      <h2 className="text-[15px] font-semibold">{title}</h2>
      {children && <p className="max-w-prose text-[13px] text-ink-muted">{children}</p>}
      {action && <div className="mt-2">{action}</div>}
    </div>
  );
}

const badgeTones = {
  neutral: 'bg-ink/8 text-ink-muted',
  accent: 'bg-accent-soft text-accent',
  warn: 'bg-warn-soft text-warn',
  danger: 'bg-danger-soft text-danger',
} as const;

export function Badge({ tone = 'neutral', children }: { tone?: keyof typeof badgeTones; children: ReactNode }) {
  return (
    <span className={cn('inline-flex h-5 items-center rounded px-1.5 text-[11px] font-medium', badgeTones[tone])}>
      {children}
    </span>
  );
}

/**
 * A modal dialog built on the native <dialog> element (focus trapping and Escape
 * come from the browser). Render it with open={true} to show it.
 */
export function Dialog({
  open,
  onClose,
  title,
  children,
  footer,
  className,
}: {
  open: boolean;
  onClose: () => void;
  title: string;
  children: ReactNode;
  footer?: ReactNode;
  className?: string;
}) {
  const ref = useRef<HTMLDialogElement>(null);
  useEffect(() => {
    const d = ref.current;
    if (!d) return;
    if (open && !d.open) d.showModal();
    if (!open && d.open) d.close();
  }, [open]);
  return (
    <dialog
      ref={ref}
      onClose={onClose}
      aria-label={title}
      className={cn(
        'm-auto w-full max-w-lg rounded-lg border border-line bg-panel p-0 text-ink shadow-paper backdrop:bg-black/40',
        className,
      )}
    >
      <div className="border-b border-line px-5 py-4">
        <h2 className="text-[15px] font-semibold">{title}</h2>
      </div>
      <div className="px-5 py-4">{children}</div>
      {footer && <div className="flex justify-end gap-2 border-t border-line px-5 py-3">{footer}</div>}
    </dialog>
  );
}
