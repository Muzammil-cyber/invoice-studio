import { createFileRoute } from '@tanstack/react-router';
import { z } from 'zod';
import { Reports } from '@/features/finance/reports';

const search = z.object({
  period: z.enum(['month', 'last-month', 'quarter', 'year', 'custom']).optional(),
  from: z
    .string()
    .regex(/^\d{4}-\d{2}-\d{2}$/)
    .optional(),
  to: z
    .string()
    .regex(/^\d{4}-\d{2}-\d{2}$/)
    .optional(),
  basis: z.enum(['none', 'latest', 'transaction_date']).optional(),
});

export const Route = createFileRoute('/reports')({ validateSearch: search, component: Page });

function Page() {
  const s = Route.useSearch();
  const navigate = Route.useNavigate();
  return (
    <Reports search={s} onSearch={(next) => navigate({ search: (prev) => ({ ...prev, ...next }), replace: true })} />
  );
}
