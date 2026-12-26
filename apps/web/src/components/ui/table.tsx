import type { ComponentProps } from 'react';
import { cn } from '@/lib/cn';

/** Plain data table styles. Right-align numeric columns with className="text-right". */
export function Table({ className, ...props }: ComponentProps<'table'>) {
  return <table className={cn('w-full border-collapse text-[13px]', className)} {...props} />;
}

export function Th({ className, ...props }: ComponentProps<'th'>) {
  return (
    <th
      className={cn('border-b border-line px-3 py-2 text-left text-[12px] font-medium text-ink-muted', className)}
      {...props}
    />
  );
}

export function Td({ className, ...props }: ComponentProps<'td'>) {
  return <td className={cn('border-b border-line px-3 py-2.5 align-top', className)} {...props} />;
}

/** A table row that opens something when clicked; keep a real link inside for keyboard users. */
export function RowLink({ className, ...props }: ComponentProps<'tr'>) {
  return <tr className={cn('cursor-pointer hover:bg-ink/3', className)} {...props} />;
}
