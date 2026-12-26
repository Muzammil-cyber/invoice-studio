import { createFileRoute } from '@tanstack/react-router';
import { AccountDetail } from '@/features/finance/account-detail';

export const Route = createFileRoute('/accounts/$accountId')({ component: Page });

function Page() {
  const { accountId } = Route.useParams();
  return <AccountDetail accountId={accountId} />;
}
