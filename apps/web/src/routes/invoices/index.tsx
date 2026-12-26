import { createFileRoute } from '@tanstack/react-router';
import { z } from 'zod';
import { InvoiceList } from '@/features/invoices/invoice-list';

const tabs = ['all', 'draft', 'unpaid', 'overdue', 'paid', 'void'] as const;

export const Route = createFileRoute('/invoices/')({
  validateSearch: z.object({
    status: z.enum(tabs).optional().catch(undefined),
    client: z.string().optional().catch(undefined),
    q: z.string().optional().catch(undefined),
  }),
  component: Page,
});

function Page() {
  const search = Route.useSearch();
  const navigate = Route.useNavigate();
  return (
    <InvoiceList
      search={search}
      onSearch={(next) => void navigate({ search: (prev) => ({ ...prev, ...next }), replace: true })}
    />
  );
}
