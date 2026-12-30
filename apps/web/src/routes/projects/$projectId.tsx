import {
  ApiError,
  deleteProject,
  type Project,
  type ProjectSummary,
  useGetProject,
  useGetProjectSummary,
  useListRecurringSchedules,
  useListWorkLogs,
} from '@invoice-studio/api-client';
import { useQueryClient } from '@tanstack/react-query';
import { createFileRoute, Link, useNavigate } from '@tanstack/react-router';
import { ArrowLeft, FilePlus2, Pencil, Receipt, Trash2 } from 'lucide-react';
import { type ReactNode, useState } from 'react';
import { Button, buttonVariants } from '@/components/ui/controls';
import { Badge, PageBody, PageHeader } from '@/components/ui/page';
import { Table, Td, Th } from '@/components/ui/table';
import { ProjectContractTerms } from '@/features/ai/contract-terms';
import { ConfirmDialog } from '@/features/payments/confirm-dialog';
import { cadence, liveSchedule } from '@/features/work/billing-model';
import { ProjectDialog } from '@/features/work/project-dialog';
import { EstimateStatusBadge, Loading, ProjectStatusBadge } from '@/features/work/shared';
import { BillWorkDialog, QuickEntry, WorkLogTable } from '@/features/work/time';
import { errorMessage, unwrap } from '@/lib/api';
import { formatDate, formatMoney } from '@/lib/format';

export const Route = createFileRoute('/projects/$projectId')({ component: ProjectPage });

function ProjectPage() {
  const { projectId } = Route.useParams();
  const q = useGetProject(projectId);
  if (q.isPending) {
    return (
      <PageBody>
        <Loading label="Loading project…" />
      </PageBody>
    );
  }
  if (q.isError) {
    const missing = q.error instanceof ApiError && q.error.status === 404;
    return (
      <>
        <PageHeader title={missing ? 'Project not found' : "The project couldn't be loaded"} />
        <PageBody className="grid justify-items-start gap-4">
          <p className="text-[13px] text-ink-muted">{missing ? 'Check the link.' : errorMessage(q.error)}</p>
          <Link to="/projects" className={buttonVariants()}>
            Back to projects
          </Link>
        </PageBody>
      </>
    );
  }
  return <ProjectView key={projectId} project={unwrap(q.data)} />;
}

function ProjectView({ project }: { project: Project }) {
  const summary = useGetProjectSummary(project.id);
  const logs = useListWorkLogs({ project: project.id, limit: 100 });
  const [editing, setEditing] = useState(false);
  const [billing, setBilling] = useState(false);
  const [confirming, setConfirming] = useState(false);
  const [deleting, setDeleting] = useState(false);
  const [deleteError, setDeleteError] = useState<string | null>(null);
  const navigate = useNavigate();
  const qc = useQueryClient();
  async function remove() {
    setDeleting(true);
    setDeleteError(null);
    try {
      await deleteProject(project.id);
      await navigate({ to: '/projects' });
      // Its queries are gone with the page; everything else refetches.
      qc.removeQueries({ predicate: (q) => String(q.queryKey[0]).startsWith(`/api/v1/projects/${project.id}`) });
      await qc.invalidateQueries();
    } catch (err) {
      setDeleteError(errorMessage(err));
      setDeleting(false);
    }
  }
  const s = summary.data ? unwrap(summary.data) : undefined;
  const schedules = useListRecurringSchedules({ client: project.clientId });
  const schedule = schedules.data ? liveSchedule(unwrap(schedules.data), project.id) : undefined;
  const unbilled = s?.work.some((w) => Number(w.unbilledAmount) > 0) ?? false;

  return (
    <>
      <PageHeader
        title={
          <span className="flex items-center gap-2">
            {project.name} <ProjectStatusBadge status={project.status} />
          </span>
        }
        description={
          <>
            <Link to="/clients/$clientId" params={{ clientId: project.clientId }} className="hover:underline">
              {project.clientName}
            </Link>
            {project.hourlyRate && ` · ${formatMoney(project.hourlyRate, project.currency)} per hour`}
            {` · ${project.currency}`}
            {project.paymentTerms != null && ` · ${project.paymentTerms} days to pay`}
            {schedule &&
              ` · ${schedule.billTime ? 'hours' : formatMoney(schedule.total, schedule.currency)} billed ${cadence(schedule)}${schedule.status === 'paused' ? ' (paused)' : schedule.nextRunDate ? `, next draft ${formatDate(schedule.nextRunDate)}` : ''}`}
            {(project.startDate || project.endDate) &&
              ` · ${project.startDate ? formatDate(project.startDate) : '…'} – ${project.endDate ? formatDate(project.endDate) : 'open-ended'}`}
          </>
        }
        actions={
          <>
            <Link to="/projects" className={buttonVariants({ variant: 'ghost' })}>
              <ArrowLeft className="size-3.5" aria-hidden /> Projects
            </Link>
            <Button onClick={() => setEditing(true)}>
              <Pencil className="size-3.5" aria-hidden /> Edit project
            </Button>
            <Button
              variant="ghost"
              className="text-danger"
              onClick={() => {
                setDeleteError(null);
                setConfirming(true);
              }}
            >
              <Trash2 className="size-3.5" aria-hidden /> Delete
            </Button>
            <ProjectContractTerms project={project} />
            <Link
              to="/estimates/new"
              search={{ client: project.clientId, project: project.id }}
              className={buttonVariants()}
            >
              <FilePlus2 className="size-3.5" aria-hidden /> New estimate
            </Link>
            <Button variant="primary" onClick={() => setBilling(true)} disabled={!unbilled}>
              <Receipt className="size-3.5" aria-hidden /> Bill unbilled work
            </Button>
          </>
        }
      />
      <PageBody className="grid gap-8">
        {summary.isError && <p className="text-[13px] text-danger">{errorMessage(summary.error)}</p>}
        {s && <SummaryFigures summary={s} currency={project.currency} />}

        <Section title="Time">
          <QuickEntry projectId={project.id} />
          {logs.data && unwrap(logs.data).items.length > 0 ? (
            <WorkLogTable items={unwrap(logs.data).items} showProject={false} />
          ) : (
            <p className="text-[13px] text-ink-muted">No time logged on this project yet.</p>
          )}
        </Section>

        {s && <EstimatesAndInvoices summary={s} />}
      </PageBody>
      <ConfirmDialog
        open={confirming}
        title={`Delete ${project.name}?`}
        confirmLabel="Delete project"
        danger
        pending={deleting}
        error={deleteError}
        onClose={() => setConfirming(false)}
        onConfirm={() => void remove()}
      >
        <p>
          This removes the project and its billing schedule. Its contracts stay with the client. It can't be undone.
        </p>
        <p className="text-ink-muted">A project with logged time, expenses, estimates or invoices can't be deleted.</p>
      </ConfirmDialog>
      {editing && <ProjectDialog open project={project} onClose={() => setEditing(false)} />}
      {billing && (
        <BillWorkDialog
          open
          onClose={() => setBilling(false)}
          projectId={project.id}
          title={`Bill unbilled work on ${project.name}`}
        />
      )}
    </>
  );
}

function Section({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section className="grid gap-3">
      <h2 className="text-[15px] font-semibold">{title}</h2>
      {children}
    </section>
  );
}

function Figure({ label, children, help }: { label: string; children: ReactNode; help?: ReactNode }) {
  return (
    <div className="grid content-start gap-1">
      <dt className="text-[12px] text-ink-muted">{label}</dt>
      <dd className="text-[18px] font-semibold tabular-nums">{children}</dd>
      {help && <dd className="text-[12px] text-ink-muted">{help}</dd>}
    </div>
  );
}

function SummaryFigures({ summary: s, currency }: { summary: ProjectSummary; currency: string }) {
  const m = (v: string) => formatMoney(v, currency);
  const none = <span className="text-ink-muted">—</span>;
  return (
    <dl className="grid gap-x-10 gap-y-4 border-b border-line pb-6 sm:grid-cols-4">
      <Figure label="Logged">
        {s.work.length
          ? s.work.map((w) => (
              <div key={`${w.unit}-${w.currency}`}>
                {w.quantity} {w.unit}
              </div>
            ))
          : none}
      </Figure>
      <Figure label="Unbilled work" help="Billable, not on an invoice yet">
        {s.work.length
          ? s.work.map((w) => <div key={`${w.unit}-${w.currency}`}>{formatMoney(w.unbilledAmount, w.currency)}</div>)
          : none}
      </Figure>
      <Figure label="Expenses" help={s.expenses.length ? 'Total, of which unbilled' : undefined}>
        {s.expenses.length
          ? s.expenses.map((e) => (
              <div key={e.currency}>
                {formatMoney(e.total, e.currency)}
                <span className="text-[13px] font-normal text-ink-muted">
                  {' '}
                  ({formatMoney(e.unbilledAmount, e.currency)})
                </span>
              </div>
            ))
          : none}
      </Figure>
      <Figure
        label="Budget"
        help={s.budget ? `${s.budget.percentUsed}% used · ${m(s.budget.remaining)} left` : 'No budget set'}
      >
        {s.budget ? `${m(s.budget.used)} of ${m(s.budget.amount)}` : none}
      </Figure>
    </dl>
  );
}

function EstimatesAndInvoices({ summary: s }: { summary: ProjectSummary }) {
  return (
    <div className="grid gap-8 lg:grid-cols-2">
      <Section title="Estimates">
        {s.estimates.length === 0 ? (
          <p className="text-[13px] text-ink-muted">No estimates for this project.</p>
        ) : (
          <div className="rounded-lg border border-line bg-panel">
            <Table aria-label="Project estimates">
              <thead>
                <tr>
                  <Th>Number</Th>
                  <Th>Status</Th>
                  <Th className="text-right">Total</Th>
                </tr>
              </thead>
              <tbody>
                {s.estimates.map((e) => (
                  <tr key={e.id}>
                    <Td>
                      <Link
                        to="/estimates/$estimateId"
                        params={{ estimateId: e.id }}
                        className="text-accent hover:underline"
                      >
                        {e.number}
                      </Link>
                    </Td>
                    <Td>
                      <EstimateStatusBadge status={e.displayStatus} />
                    </Td>
                    <Td className="text-right tabular-nums">{formatMoney(e.total, e.currency)}</Td>
                  </tr>
                ))}
              </tbody>
            </Table>
          </div>
        )}
      </Section>
      <Section title="Invoices">
        {s.invoices.length === 0 ? (
          <p className="text-[13px] text-ink-muted">Nothing from this project has been invoiced yet.</p>
        ) : (
          <div className="rounded-lg border border-line bg-panel">
            <Table aria-label="Project invoices">
              <thead>
                <tr>
                  <Th>Invoice</Th>
                  <Th>Issued</Th>
                  <Th className="text-right">Total</Th>
                  <Th className="text-right">Balance</Th>
                </tr>
              </thead>
              <tbody>
                {s.invoices.map((i) => (
                  <tr key={i.id}>
                    <Td>
                      <Link
                        to="/invoices/$invoiceId"
                        params={{ invoiceId: i.id }}
                        className="text-accent hover:underline"
                      >
                        {i.number ?? 'Draft'}
                      </Link>
                      {i.status !== 'issued' && (
                        <span className="ml-2">
                          <Badge>{i.status === 'draft' ? 'Draft' : 'Void'}</Badge>
                        </span>
                      )}
                    </Td>
                    <Td>{formatDate(i.issueDate)}</Td>
                    <Td className="text-right tabular-nums">{formatMoney(i.total, i.currency)}</Td>
                    <Td className="text-right tabular-nums">{formatMoney(i.balance, i.currency)}</Td>
                  </tr>
                ))}
              </tbody>
            </Table>
          </div>
        )}
      </Section>
    </div>
  );
}
