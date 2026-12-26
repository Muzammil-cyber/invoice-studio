import type { ComponentProps, ReactNode } from 'react';
import { cn } from '@/lib/cn';

const inputBase =
  'w-full rounded-md border border-line bg-panel px-2.5 text-[13px] text-ink placeholder:text-ink-muted/70 hover:border-line-strong aria-invalid:border-danger';

export function TextInput({ className, ...props }: ComponentProps<'input'>) {
  return <input className={cn(inputBase, 'h-8', className)} {...props} />;
}

export function TextArea({ className, rows = 3, ...props }: ComponentProps<'textarea'>) {
  return <textarea rows={rows} className={cn(inputBase, 'resize-y py-1.5 leading-snug', className)} {...props} />;
}

/**
 * A labelled form field with optional help text and an error message.
 * Pass the control as children; give it `aria-invalid={!!error}` when there is an error.
 */
export function FormField({
  label,
  help,
  error,
  className,
  children,
}: {
  label: string;
  help?: ReactNode;
  error?: string;
  className?: string;
  children: ReactNode;
}) {
  return (
    // biome-ignore lint/a11y/noLabelWithoutControl: the control is passed in as children, which wrapping labels associate.
    <label className={cn('grid content-start gap-1.5', className)}>
      <span className="text-[12px] font-medium text-ink">{label}</span>
      {children}
      {error ? (
        <span className="text-[12px] text-danger">{error}</span>
      ) : help ? (
        <span className="text-[12px] text-ink-muted">{help}</span>
      ) : null}
    </label>
  );
}

/** A problem that stops the form from saving, shown above its actions. */
export function FormError({ children }: { children?: ReactNode }) {
  if (!children) return null;
  return (
    <div role="alert" className="rounded-md bg-danger-soft px-3 py-2 text-[13px] text-danger">
      {children}
    </div>
  );
}

/** Groups related fields under a heading, with an optional description. */
export function FormSection({
  title,
  description,
  children,
}: {
  title: string;
  description?: string;
  children: ReactNode;
}) {
  return (
    <section className="grid gap-4 border-b border-line py-6 last:border-b-0 md:grid-cols-[220px_1fr] md:gap-8">
      <div>
        <h2 className="text-[14px] font-semibold">{title}</h2>
        {description && <p className="mt-1 text-[13px] text-ink-muted">{description}</p>}
      </div>
      <div className="grid max-w-xl gap-4">{children}</div>
    </section>
  );
}
