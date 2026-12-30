import {
  ApiError,
  type ClientDetail,
  getGetClientQueryKey,
  useArchiveClient,
  useDeleteClient,
  useGetClient,
  useUnarchiveClient,
  useUpdateClient,
} from '@invoice-studio/api-client';
import { useQueryClient } from '@tanstack/react-query';
import { createFileRoute, Link, useNavigate } from '@tanstack/react-router';
import { ArrowLeft, FileText, LoaderCircle } from 'lucide-react';
import { type ReactNode, useState } from 'react';
import { Button, buttonVariants } from '@/components/ui/controls';
import { FormError } from '@/components/ui/form';
import { Badge, Dialog, PageBody, PageHeader } from '@/components/ui/page';
import { UsualInvoiceButton } from '@/features/ai/usual-invoice';
import { Balances } from '@/features/clients/balances';
import { ClientForm } from '@/features/clients/client-form';
import { countryName } from '@/features/clients/countries';
import { fromClient } from '@/features/clients/form-state';
import { invalidateClients } from '@/features/clients/queries';
import { ClientWork } from '@/features/work/links';
import { errorMessage, unwrap } from '@/lib/api';
import { formatDate } from '@/lib/format';

export const Route = createFileRoute('/clients/$clientId')({ component: ClientPage });

function ClientPage() {
  const { clientId } = Route.useParams();
  const query = useGetClient(clientId);

  if (query.isPending) {
    return (
      <PageBody>
        <p className="flex items-center gap-2 text-[13px] text-ink-muted">
          <LoaderCircle className="size-4 animate-spin" aria-hidden /> Loading client…
        </p>
      </PageBody>
    );
  }
  if (query.isError) {
    const missing = query.error instanceof ApiError && query.error.status === 404;
    return (
      <>
        <PageHeader title={missing ? 'Client not found' : "The client couldn't be loaded"} />
        <PageBody className="grid justify-items-start gap-4">
          <p className="text-[13px] text-ink-muted">
            {missing ? 'This client may have been deleted.' : errorMessage(query.error)}
          </p>
          <Link to="/clients" className={buttonVariants()}>
            Back to clients
          </Link>
        </PageBody>
      </>
    );
  }
  // Remount the form when a different client loads so it starts from that client's values.
  return <ClientView key={clientId} client={unwrap(query.data)} />;
}

function ClientView({ client }: { client: ClientDetail }) {
  const queryClient = useQueryClient();
  const navigate = useNavigate();
  const update = useUpdateClient();
  const archive = useArchiveClient();
  const unarchive = useUnarchiveClient();
  const remove = useDeleteClient();
  const [saved, setSaved] = useState(false);
  const [formVersion, setFormVersion] = useState(0);
  const [confirmDelete, setConfirmDelete] = useState(false);
  const [confirmArchive, setConfirmArchive] = useState(false);

  const refresh = (c: ClientDetail) => {
    queryClient.setQueryData(getGetClientQueryKey(c.id), { data: c, status: 200, headers: new Headers() });
    return invalidateClients(queryClient);
  };

  const saveFailed = update.error && !(update.error instanceof ApiError && update.error.status === 422);
  const archived = Boolean(client.archivedAt);
  const counts = client.invoiceCounts;
  const invoiceTotal = counts.draft + counts.issued + counts.void;

  return (
    <>
      <PageHeader
        title={
          <span className="flex items-center gap-2">
            {client.name}
            {archived && <Badge>Archived</Badge>}
          </span>
        }
        description={[client.contactName, client.email, client.country && countryName(client.country)]
          .filter(Boolean)
          .join(', ')}
        actions={
          <>
            <Link to="/clients" className={buttonVariants({ variant: 'ghost' })}>
              <ArrowLeft className="size-3.5" aria-hidden />
              Clients
            </Link>
            <Link to="/invoices" search={{ client: client.id }} className={buttonVariants()}>
              <FileText className="size-3.5" aria-hidden />
              Invoices for this client
            </Link>
            {!archived && <UsualInvoiceButton clientId={client.id} />}
          </>
        }
      />
      <PageBody className="py-0">
        {archived && (
          <div className="mt-6 flex flex-wrap items-center justify-between gap-3 rounded-md bg-warn-soft px-4 py-3 text-[13px] text-warn">
            <span>
              Archived on {formatDate(client.archivedAt)}. This client is hidden from lists and can't be picked for new
              invoices.
            </span>
            <Button
              size="sm"
              disabled={unarchive.isPending}
              onClick={() => unarchive.mutate({ id: client.id }, { onSuccess: (res) => refresh(unwrap(res)) })}
            >
              Restore client
            </Button>
          </div>
        )}
        {unarchive.isError && (
          <div className="mt-3">
            <FormError>The client wasn't restored: {errorMessage(unarchive.error)}</FormError>
          </div>
        )}

        <dl className="grid gap-x-10 gap-y-4 border-b border-line py-6 sm:grid-cols-3">
          <Figure label="Outstanding" help="Still owed on issued invoices">
            <Balances amounts={client.outstanding} className="grid" />
          </Figure>
          <Figure label="Credit" help="Paid but not yet applied to an invoice">
            <Balances amounts={client.credit} className="grid" />
          </Figure>
          <Figure label="Invoices">
            {invoiceTotal === 0 ? (
              <span className="text-ink-muted">None yet</span>
            ) : (
              <span>
                {counts.issued} issued
                {counts.draft > 0 && `, ${counts.draft} draft`}
                {counts.void > 0 && `, ${counts.void} void`}
              </span>
            )}
          </Figure>
        </dl>

        <ClientForm
          key={formVersion}
          initial={fromClient(client)}
          formError={saveFailed ? `Your changes weren't saved: ${errorMessage(update.error)}` : undefined}
          onSave={async (body) => {
            setSaved(false);
            const c = unwrap(await update.mutateAsync({ id: client.id, data: body }));
            await refresh(c);
            setFormVersion((v) => v + 1);
            setSaved(true);
          }}
          actions={
            <>
              <Button type="submit" variant="primary" disabled={update.isPending}>
                {update.isPending ? 'Saving…' : 'Save changes'}
              </Button>
              {saved && (
                <span role="status" className="self-center text-[13px] text-ink-muted">
                  Changes saved. Invoices already issued keep the details they were issued with.
                </span>
              )}
            </>
          }
        />

        <ClientWork clientId={client.id} />

        <section className="grid gap-4 border-t border-line py-6 md:grid-cols-[220px_1fr] md:gap-8">
          <div>
            <h2 className="text-[14px] font-semibold">Archive or delete</h2>
          </div>
          <div className="grid max-w-xl gap-5">
            {!archived && (
              <Action
                title="Archive client"
                body="Hides the client from lists and pickers. Their invoices and payments stay, and you can restore the client at any time."
                button={<Button onClick={() => setConfirmArchive(true)}>Archive client</Button>}
              />
            )}
            <Action
              title="Delete client"
              body={
                client.canDelete
                  ? 'Removes the client for good, with its projects, contracts and billing schedules.'
                  : 'This client has invoices, payments, estimates, expenses or logged time, so it can’t be deleted: those records need it. Archive the client instead.'
              }
              button={
                <Button
                  className="text-danger"
                  disabled={!client.canDelete}
                  onClick={() => {
                    remove.reset();
                    setConfirmDelete(true);
                  }}
                >
                  Delete client
                </Button>
              }
            />
          </div>
        </section>
      </PageBody>

      <Dialog
        open={confirmArchive}
        onClose={() => setConfirmArchive(false)}
        title={`Archive ${client.name}?`}
        footer={
          <>
            <Button variant="ghost" onClick={() => setConfirmArchive(false)}>
              Cancel
            </Button>
            <Button
              variant="primary"
              disabled={archive.isPending}
              onClick={() =>
                archive.mutate(
                  { id: client.id },
                  {
                    onSuccess: async (res) => {
                      await refresh(unwrap(res));
                      setConfirmArchive(false);
                    },
                  },
                )
              }
            >
              Archive client
            </Button>
          </>
        }
      >
        <p className="text-[13px]">
          The client disappears from your client list and from pickers. Their invoices, payments and credit are kept,
          and you can restore the client later.
        </p>
        {archive.isError && <FormError>The client wasn't archived: {errorMessage(archive.error)}</FormError>}
      </Dialog>

      <Dialog
        open={confirmDelete}
        onClose={() => setConfirmDelete(false)}
        title={`Delete ${client.name}?`}
        footer={
          <>
            <Button variant="ghost" onClick={() => setConfirmDelete(false)}>
              Cancel
            </Button>
            <Button
              variant="primary"
              className="bg-danger hover:bg-danger/90"
              disabled={remove.isPending}
              onClick={async () => {
                try {
                  await remove.mutateAsync({ id: client.id });
                } catch {
                  return; // shown below
                }
                await invalidateClients(queryClient);
                queryClient.removeQueries({ queryKey: getGetClientQueryKey(client.id) });
                navigate({ to: '/clients' });
              }}
            >
              Delete client
            </Button>
          </>
        }
      >
        <div className="grid gap-3 text-[13px]">
          <p>
            This removes the client and their details for good, along with their projects, contracts (and attached
            files) and billing schedules. It can't be undone.
          </p>
          {remove.isError && (
            <FormError>
              {remove.error instanceof ApiError && remove.error.status === 409
                ? 'This client now has records, so it can’t be deleted. Archive the client instead.'
                : `The client wasn't deleted: ${errorMessage(remove.error)}`}
            </FormError>
          )}
        </div>
      </Dialog>
    </>
  );
}

function Figure({ label, help, children }: { label: string; help?: string; children: ReactNode }) {
  return (
    <div className="grid content-start gap-1">
      <dt className="text-[12px] text-ink-muted">{label}</dt>
      <dd className="text-[18px] font-semibold tabular-nums">{children}</dd>
      {help && <dd className="text-[12px] text-ink-muted">{help}</dd>}
    </div>
  );
}

function Action({ title, body, button }: { title: string; body: string; button: ReactNode }) {
  return (
    <div className="flex flex-wrap items-start justify-between gap-4">
      <div className="max-w-sm">
        <h3 className="text-[13px] font-medium">{title}</h3>
        <p className="mt-0.5 text-[13px] text-ink-muted">{body}</p>
      </div>
      {button}
    </div>
  );
}
