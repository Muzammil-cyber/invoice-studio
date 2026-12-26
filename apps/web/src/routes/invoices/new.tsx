import { createFileRoute } from '@tanstack/react-router';
import { z } from 'zod';
import { NewInvoice } from '@/features/invoices/new-invoice';

export const Route = createFileRoute('/invoices/new')({
  validateSearch: z.object({ client: z.string().optional().catch(undefined) }),
  component: Page,
});

function Page() {
  const { client } = Route.useSearch();
  return <NewInvoice clientId={client} />;
}
