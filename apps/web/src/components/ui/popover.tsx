import { type ComponentProps, type ReactNode, useEffect, useId, useRef, useState } from 'react';
import { Button } from '@/components/ui/controls';
import { cn } from '@/lib/cn';

type Props = {
  /** Accessible name of the trigger (and of the panel). */
  label: string;
  /** The trigger's visible content. */
  trigger: ReactNode;
  /** `menu` renders a list of `MenuItem`s; `panel` renders arbitrary controls. */
  kind?: 'menu' | 'panel';
  align?: 'start' | 'end';
  className?: string;
  /** The content; a function receives `close`. */
  children: ReactNode | ((close: () => void) => ReactNode);
};

/**
 * A small dropdown: a button that opens a floating panel below it. It closes on
 * Escape (focus returns to the button), on a click outside, and when a menu
 * item is chosen. Menus move focus with the arrow keys.
 */
export function Popover({ label, trigger, kind = 'panel', align = 'end', className, children }: Props) {
  const [open, setOpen] = useState(false);
  const root = useRef<HTMLDivElement>(null);
  const button = useRef<HTMLButtonElement>(null);
  const panelId = useId();

  useEffect(() => {
    if (!open) return;
    const onPointer = (e: PointerEvent) => {
      if (!root.current?.contains(e.target as Node)) setOpen(false);
    };
    document.addEventListener('pointerdown', onPointer);
    return () => document.removeEventListener('pointerdown', onPointer);
  }, [open]);

  useEffect(() => {
    if (open && kind === 'menu') root.current?.querySelector<HTMLElement>('[role="menuitem"]:not(:disabled)')?.focus();
  }, [open, kind]);

  const close = () => setOpen(false);

  function onKeyDown(e: React.KeyboardEvent) {
    if (e.key === 'Escape' && open) {
      e.stopPropagation();
      setOpen(false);
      button.current?.focus();
      return;
    }
    if (kind !== 'menu' || !open || (e.key !== 'ArrowDown' && e.key !== 'ArrowUp')) return;
    e.preventDefault();
    const items = [...(root.current?.querySelectorAll<HTMLElement>('[role="menuitem"]:not(:disabled)') ?? [])];
    const at = items.indexOf(document.activeElement as HTMLElement);
    const next = e.key === 'ArrowDown' ? (at + 1) % items.length : (at - 1 + items.length) % items.length;
    items[next]?.focus();
  }

  const panelClass = cn(
    'absolute top-full z-30 mt-1.5 min-w-48 rounded-lg border border-line bg-panel p-1.5 shadow-paper',
    align === 'end' ? 'right-0' : 'left-0',
    className,
  );
  const content = typeof children === 'function' ? children(close) : children;

  return (
    // biome-ignore lint/a11y/noStaticElementInteractions: the handler only adds Escape and arrow-key support for the controls inside.
    <div ref={root} className="relative" onKeyDown={onKeyDown}>
      <Button
        ref={button}
        variant="ghost"
        size="sm"
        aria-label={label}
        aria-haspopup={kind === 'menu' ? 'menu' : 'dialog'}
        aria-expanded={open}
        aria-controls={open ? panelId : undefined}
        onClick={() => setOpen((o) => !o)}
        className={cn('border border-line', open && 'bg-ink/5 text-ink')}
      >
        {trigger}
      </Button>
      {open &&
        (kind === 'menu' ? (
          <div id={panelId} role="menu" aria-label={label} className={panelClass}>
            {content}
          </div>
        ) : (
          <fieldset id={panelId} aria-label={label} className={cn(panelClass, 'm-0 min-w-0')}>
            {content}
          </fieldset>
        ))}
    </div>
  );
}

/** One row of a `Popover` with `kind="menu"`. */
export function MenuItem({
  icon,
  danger,
  className,
  children,
  ...props
}: ComponentProps<'button'> & { icon?: ReactNode; danger?: boolean }) {
  return (
    <button
      type="button"
      role="menuitem"
      className={cn(
        'flex h-8 w-full items-center gap-2 rounded-md px-2.5 text-left text-[13px] whitespace-nowrap hover:bg-ink/5 focus-visible:bg-ink/5 focus-visible:outline-none disabled:pointer-events-none disabled:opacity-50',
        danger ? 'text-danger' : 'text-ink',
        className,
      )}
      {...props}
    >
      {icon && <span className="grid size-4 shrink-0 place-items-center text-ink-muted">{icon}</span>}
      {children}
    </button>
  );
}

/** A divider between groups of `MenuItem`s. */
export function MenuSeparator() {
  return <hr className="my-1 h-px border-0 bg-line" />;
}
