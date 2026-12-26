import { ApiError, useCreateClient } from '@invoice-studio/api-client';
import { useQueryClient } from '@tanstack/react-query';
import { createFileRoute, Link, useNavigate } from '@tanstack/react-router';
import { Button, buttonVariants } from '@/components/ui/controls';
import { PageBody, PageHeader } from '@/components/ui/page';
import { ClientForm } from '@/features/clients/client-form';
import { emptyClient } from '@/features/clients/form-state';
import { invalidateClients } from '@/features/clients/queries';
import { errorMessage, unwrap } from '@/lib/api';

export const Route = createFileRoute('/clients/new')({ component: NewClient });

function NewClient() {
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const create = useCreateClient();
  const failed = create.error && !(create.error instanceof ApiError && create.error.status === 422);

  return (
    <>
      <PageHeader title="Add client" description="Only the name is required. You can fill in the rest later." />
      <PageBody className="py-0">
        <ClientForm
          initial={emptyClient}
          formError={failed ? `The client wasn't saved: ${errorMessage(create.error)}` : undefined}
          onSave={async (body) => {
            const c = unwrap(await create.mutateAsync({ data: body }));
            await invalidateClients(queryClient);
            navigate({ to: '/clients/$clientId', params: { clientId: c.id } });
          }}
          actions={
            <>
              <Button type="submit" variant="primary" disabled={create.isPending}>
                {create.isPending ? 'Adding…' : 'Add client'}
              </Button>
              <Link to="/clients" className={buttonVariants({ variant: 'ghost' })}>
                Cancel
              </Link>
            </>
          }
        />
      </PageBody>
    </>
  );
}
