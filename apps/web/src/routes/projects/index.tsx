import { type ListProjectsStatus, listProjects } from '@invoice-studio/api-client';
import { keepPreviousData, useInfiniteQuery } from '@tanstack/react-query';
import { createFileRoute, Link, useNavigate } from '@tanstack/react-router';
import { Plus } from 'lucide-react';
import { useState } from 'react';
import { z } from 'zod';
import { Button, buttonVariants, Segmented } from '@/components/ui/controls';
import { FormError } from '@/components/ui/form';
import { EmptyState, PageBody, PageHeader } from '@/components/ui/page';
import { Table, Td, Th } from '@/components/ui/table';
import { ProjectDialog } from '@/features/work/project-dialog';
import { Loading, ProjectStatusBadge } from '@/features/work/shared';
import { errorMessage, unwrap } from '@/lib/api';
import { formatMoney } from '@/lib/format';

const filters = ['open', 'active', 'paused', 'done', 'archived'] as const;

export const Route = createFileRoute('/projects/')({
  validateSearch: z.object({ status: z.enum(filters).optional().catch(undefined) }),
  component: ProjectsPage,
});

function ProjectsPage() {
  const search = Route.useSearch();
  const navigate = useNavigate({ from: Route.fullPath });
  const filter = search.status ?? 'open';
  const [creating, setCreating] = useState(false);
  const status: ListProjectsStatus | undefined = filter === 'open' ? undefined : filter;
  const list = useInfiniteQuery({
    queryKey: ['/api/v1/projects', 'list', status],
    queryFn: async ({ pageParam, signal }) =>
      unwrap(await listProjects({ status, cursor: pageParam, limit: 50 }, { signal })),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (last) => last.nextCursor || undefined,
    placeholderData: keepPreviousData,
  });
  const projects = list.data?.pages.flatMap((p) => p.items) ?? [];

  return (
    <>
      <PageHeader
        title="Projects"
        description="Work for each client, with its rate, budget, logged time and what is still unbilled."
        actions={
          <Button variant="primary" onClick={() => setCreating(true)}>
            <Plus className="size-3.5" aria-hidden /> New project
          </Button>
        }
      />
      <PageBody className="grid gap-5">
        <Segmented
          label="Show"
          value={filter}
          options={[
            { value: 'open', label: 'Open' },
            { value: 'active', label: 'Active' },
            { value: 'paused', label: 'Paused' },
            { value: 'done', label: 'Done' },
            { value: 'archived', label: 'Archived' },
          ]}
          onChange={(v) => navigate({ search: { status: v === 'open' ? undefined : v }, replace: true })}
        />
        {list.isError && <FormError>Projects couldn't be loaded: {errorMessage(list.error)}</FormError>}
        {list.isPending ? (
          <Loading label="Loading projects…" />
        ) : projects.length === 0 ? (
          <EmptyState
            title={filter === 'open' ? 'Start your first project' : 'No projects here'}
            action={
              filter === 'open' && (
                <Button variant="primary" onClick={() => setCreating(true)}>
                  New project
                </Button>
              )
            }
          >
            A project groups the time you log, expenses and estimates for one client, so you can bill them together.
          </EmptyState>
        ) : (
          <div className="overflow-x-auto rounded-lg border border-line bg-panel">
            <Table>
              <thead>
                <tr>
                  <Th>Project</Th>
                  <Th>Client</Th>
                  <Th>Status</Th>
                  <Th className="text-right">Rate</Th>
                  <Th className="text-right">Budget</Th>
                </tr>
              </thead>
              <tbody>
                {projects.map((p) => (
                  <tr key={p.id} className="hover:bg-ink/3">
                    <Td className="font-medium">
                      <Link
                        to="/projects/$projectId"
                        params={{ projectId: p.id }}
                        className="hover:text-accent hover:underline"
                      >
                        {p.name}
                      </Link>
                    </Td>
                    <Td>{p.clientName}</Td>
                    <Td>
                      <ProjectStatusBadge status={p.status} />
                    </Td>
                    <Td className="text-right tabular-nums">
                      {p.hourlyRate ? `${formatMoney(p.hourlyRate, p.currency)}/hr` : '—'}
                    </Td>
                    <Td className="text-right tabular-nums">{p.budget ? formatMoney(p.budget, p.currency) : '—'}</Td>
                  </tr>
                ))}
              </tbody>
            </Table>
          </div>
        )}
        {list.hasNextPage && (
          <div>
            <button
              type="button"
              className={buttonVariants()}
              onClick={() => list.fetchNextPage()}
              disabled={list.isFetchingNextPage}
            >
              {list.isFetchingNextPage ? 'Loading…' : 'Load more'}
            </button>
          </div>
        )}
      </PageBody>
      {creating && (
        <ProjectDialog
          open
          onClose={() => setCreating(false)}
          onSaved={(p) => void navigate({ to: '/projects/$projectId', params: { projectId: p.id } })}
        />
      )}
    </>
  );
}
