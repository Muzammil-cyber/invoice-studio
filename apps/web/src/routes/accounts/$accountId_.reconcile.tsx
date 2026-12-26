import { createFileRoute } from '@tanstack/react-router';
import { Reconcile } from '@/features/bank-import/reconcile-page';

export const Route = createFileRoute('/accounts/$accountId_/reconcile')({ component: Page });

function Page() {
  const { accountId } = Route.useParams();
  return <Reconcile accountId={accountId} />;
}
