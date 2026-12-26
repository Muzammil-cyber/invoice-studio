import type { InvoiceDisplayStatus } from '@invoice-studio/api-client';
import { Badge } from '@/components/ui/page';

const statuses: Record<InvoiceDisplayStatus, { label: string; tone: 'neutral' | 'accent' | 'warn' | 'danger' }> = {
  draft: { label: 'Draft', tone: 'neutral' },
  unpaid: { label: 'Unpaid', tone: 'neutral' },
  partial: { label: 'Partly paid', tone: 'warn' },
  overdue: { label: 'Overdue', tone: 'danger' },
  paid: { label: 'Paid', tone: 'accent' },
  void: { label: 'Void', tone: 'neutral' },
};

export function StatusBadge({ status }: { status: InvoiceDisplayStatus }) {
  const s = statuses[status];
  return <Badge tone={s.tone}>{s.label}</Badge>;
}

export const statusLabel = (status: InvoiceDisplayStatus) => statuses[status].label;
