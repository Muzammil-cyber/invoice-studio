import { createFileRoute, useNavigate } from '@tanstack/react-router';
import { z } from 'zod';
import { PaymentsList } from '@/features/payments/payments-list';

const search = z.object({
  client: z.string().optional(),
  currency: z.string().optional(),
  from: z.string().optional(),
  to: z.string().optional(),
  voided: z.boolean().optional(),
});

export const Route = createFileRoute('/payments/')({ validateSearch: search, component: Page });

function Page() {
  const filters = Route.useSearch();
  const navigate = useNavigate({ from: Route.fullPath });
  return <PaymentsList filters={filters} onFilters={(f) => navigate({ search: f, replace: true })} />;
}
