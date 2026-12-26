import { cva, type VariantProps } from 'class-variance-authority';
import { type ComponentProps, type ReactNode, useId } from 'react';
import { cn } from '@/lib/cn';

export const buttonVariants = cva(
  'inline-flex items-center justify-center gap-1.5 whitespace-nowrap rounded-md text-[13px] font-medium transition-colors disabled:pointer-events-none disabled:opacity-50',
  {
    variants: {
      variant: {
        primary: 'bg-accent text-accent-ink hover:bg-accent/90',
        secondary: 'border border-line bg-panel text-ink hover:border-line-strong',
        ghost: 'text-ink-muted hover:bg-ink/5 hover:text-ink',
        danger: 'bg-danger text-white hover:bg-danger/90',
      },
      size: { sm: 'h-7 px-2.5', md: 'h-8 px-3', icon: 'size-7' },
    },
    defaultVariants: { variant: 'secondary', size: 'md' },
  },
);

export function Button({
  className,
  variant,
  size,
  ...props
}: ComponentProps<'button'> & VariantProps<typeof buttonVariants>) {
  return <button type="button" className={cn(buttonVariants({ variant, size }), className)} {...props} />;
}

/** A labelled control row. */
export function Field({ label, hint, children }: { label: string; hint?: string; children: ReactNode }) {
  return (
    // biome-ignore lint/a11y/noLabelWithoutControl: the control is passed in as children, which wrapping labels associate.
    <label className="grid gap-1.5">
      <span className="flex items-baseline justify-between text-[12px] text-ink-muted">
        {label}
        {hint && <span className="tabular-nums">{hint}</span>}
      </span>
      {children}
    </label>
  );
}

export function Select({ className, ...props }: ComponentProps<'select'>) {
  return (
    <select
      className={cn(
        'h-8 w-full rounded-md border border-line bg-panel px-2 text-[13px] text-ink hover:border-line-strong',
        className,
      )}
      {...props}
    />
  );
}

export function Range({ className, ...props }: ComponentProps<'input'>) {
  return <input type="range" className={cn('w-full accent-[var(--accent)]', className)} {...props} />;
}

export function ColorField({
  value,
  onChange,
  label,
}: {
  value: string;
  onChange: (v: string) => void;
  label: string;
}) {
  return (
    <label className="flex items-center gap-2 text-[13px]">
      <span className="relative size-7 shrink-0 overflow-hidden rounded-md border border-line">
        <input
          type="color"
          value={value}
          onChange={(e) => onChange(e.target.value.toUpperCase())}
          className="absolute -inset-2 size-12 cursor-pointer border-0 bg-transparent p-0"
          aria-label={label}
        />
      </span>
      <span className="flex-1">{label}</span>
      <span className="font-mono text-[12px] text-ink-muted uppercase">{value}</span>
    </label>
  );
}

export function Switch({
  checked,
  onChange,
  label,
}: {
  checked: boolean;
  onChange: (v: boolean) => void;
  label: string;
}) {
  return (
    <label className="flex cursor-pointer items-center justify-between gap-3 text-[13px]">
      <span>{label}</span>
      <button
        type="button"
        role="switch"
        aria-checked={checked}
        onClick={() => onChange(!checked)}
        className={cn(
          'relative h-5 w-9 shrink-0 rounded-full transition-colors',
          checked ? 'bg-accent' : 'bg-line-strong',
        )}
      >
        <span
          className={cn(
            'absolute top-0.5 left-0.5 size-4 rounded-full bg-white shadow transition-transform',
            checked && 'translate-x-4',
          )}
        />
      </button>
    </label>
  );
}

/** A small segmented control for 2–4 mutually exclusive options, built on native radios. */
export function Segmented<T extends string>({
  value,
  options,
  onChange,
  label,
}: {
  value: T;
  options: { value: T; label: string; disabled?: boolean; title?: string }[];
  onChange: (v: T) => void;
  label: string;
}) {
  const name = useId();
  return (
    <fieldset aria-label={label} className="m-0 inline-flex min-w-0 rounded-md border border-line bg-panel p-0.5">
      {options.map((o) => (
        <label
          key={o.value}
          title={o.title}
          className={cn(
            'relative grid h-6 cursor-pointer place-items-center rounded px-2.5 text-[12px] font-medium text-ink-muted transition-colors has-disabled:cursor-default has-disabled:opacity-40 has-focus-visible:outline-2 has-focus-visible:outline-accent',
            value === o.value ? 'bg-ink text-chrome' : 'hover:text-ink',
          )}
        >
          <input
            type="radio"
            className="sr-only"
            name={name}
            value={o.value}
            checked={value === o.value}
            disabled={o.disabled}
            onChange={() => onChange(o.value)}
          />
          {o.label}
        </label>
      ))}
    </fieldset>
  );
}

export function PanelSection({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section className="grid gap-3 border-b border-line px-4 py-4 last:border-b-0">
      <h2 className="text-[13px] font-semibold">{title}</h2>
      {children}
    </section>
  );
}
