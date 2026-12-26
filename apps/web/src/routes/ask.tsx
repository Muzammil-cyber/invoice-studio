import { createFileRoute, Link } from '@tanstack/react-router';
import { z } from 'zod';
import { buttonVariants, Segmented } from '@/components/ui/controls';
import { EmptyState, PageBody, PageHeader } from '@/components/ui/page';
import { DocumentReader } from '@/features/ai/document-reader';
import { FinanceQuestions } from '@/features/ai/finance-questions';
import { useAIFeature } from '@/features/ai/use-ai';

// Ask AI: questions about your own invoices and payments (read-only lookups),
// and reading contract terms from pasted text or a text PDF. Both are optional
// AI features; see Settings → AI.
export const Route = createFileRoute('/ask')({
  validateSearch: z.object({ tab: z.enum(['finance', 'documents']).optional() }),
  component: AskPage,
});

function AskPage() {
  const { tab = 'finance' } = Route.useSearch();
  const navigate = Route.useNavigate();
  const finance = useAIFeature('finance_qa');
  const documents = useAIFeature('documents');
  const feature = tab === 'finance' ? finance : documents;
  return (
    <>
      <PageHeader
        title="Ask AI"
        description="Answers come from read-only lookups of your own data, with the dates, currency and assumptions used. AI never changes anything."
        actions={
          <Segmented
            label="Ask about"
            value={tab}
            onChange={(t) => navigate({ search: { tab: t } })}
            options={[
              { value: 'finance', label: 'Your money' },
              { value: 'documents', label: 'A contract' },
            ]}
          />
        }
      />
      <PageBody>
        {!feature.available ? (
          <EmptyState
            title={tab === 'finance' ? 'Finance questions are off' : 'Document understanding is off'}
            action={
              <Link to="/settings/ai" className={buttonVariants()}>
                Open AI settings
              </Link>
            }
          >
            {feature.reason}
          </EmptyState>
        ) : tab === 'finance' ? (
          <FinanceQuestions />
        ) : (
          <DocumentReader />
        )}
      </PageBody>
    </>
  );
}
