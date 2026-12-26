import { createFileRoute } from '@tanstack/react-router';
import { StatementImport } from '@/features/bank-import/import-page';

export const Route = createFileRoute('/accounts/$accountId_/import')({ component: Page });

function Page() {
  const { accountId } = Route.useParams();
  return <StatementImport accountId={accountId} />;
}
