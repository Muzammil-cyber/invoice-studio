// Work records shown on other pages: a client's projects and estimates, and
// where an invoice's lines came from.
import { useGetInvoiceSources, useListEstimates, useListProjects } from '@invoice-studio/api-client';
import { Link } from '@tanstack/react-router';
import { buttonVariants } from '@/components/ui/controls';
import { unwrap } from '@/lib/api';
import { formatMoney } from '@/lib/format';
import { EstimateStatusBadge, ProjectStatusBadge } from './shared';

/** The client's projects and estimates, for the client page. */
export function ClientWork({ clientId }: { clientId: string }) {
  const projects = useListProjects({ client: clientId, limit: 50 });
  const estimates = useListEstimates({ client: clientId, limit: 20 });
  const ps = projects.data ? unwrap(projects.data).items : [];
  const es = estimates.data ? unwrap(estimates.data).items : [];
  return (
    <section className="grid gap-4 border-t border-line py-6 md:grid-cols-[220px_1fr] md:gap-8">
      <div>
        <h2 className="text-[14px] font-semibold">Projects and estimates</h2>
      </div>
      <div className="grid max-w-xl gap-5 text-[13px]">
        <div className="grid gap-2">
          <h3 className="font-medium">Projects</h3>
          {ps.length === 0 ? (
            <p className="text-ink-muted">No projects for this client.</p>
          ) : (
            <ul aria-label="Client projects" className="grid gap-1.5">
              {ps.map((p) => (
                <li key={p.id} className="flex items-center gap-2">
                  <Link to="/projects/$projectId" params={{ projectId: p.id }} className="text-accent hover:underline">
                    {p.name}
                  </Link>
                  <ProjectStatusBadge status={p.status} />
                </li>
              ))}
            </ul>
          )}
        </div>
        <div className="grid gap-2">
          <h3 className="font-medium">Estimates</h3>
          {es.length === 0 ? (
            <p className="text-ink-muted">No estimates for this client.</p>
          ) : (
            <ul aria-label="Client estimates" className="grid gap-1.5">
              {es.map((e) => (
                <li key={e.id} className="flex items-center gap-2">
                  <Link
                    to="/estimates/$estimateId"
                    params={{ estimateId: e.id }}
                    className="text-accent hover:underline"
                  >
                    {e.number}
                  </Link>
                  <EstimateStatusBadge status={e.displayStatus} />
                  <span className="ml-auto tabular-nums">{formatMoney(e.total, e.currency)}</span>
                </li>
              ))}
            </ul>
          )}
        </div>
        <div className="flex gap-2">
          <Link to="/estimates/new" search={{ client: clientId }} className={buttonVariants({ size: 'sm' })}>
            New estimate
          </Link>
        </div>
      </div>
    </section>
  );
}

/** "Created from estimate EST-…", and the time and expenses billed on the invoice. Renders nothing otherwise. */
export function InvoiceSourcesPanel({ invoiceId }: { invoiceId: string }) {
  const q = useGetInvoiceSources(invoiceId);
  const s = q.data ? unwrap(q.data) : undefined;
  if (!s || (!s.estimate && !s.workLogs.length && !s.expenses.length)) return null;
  return (
    <section aria-label="Billed from" className="grid gap-1.5 rounded-md bg-ink/5 px-3 py-2.5 text-[13px]">
      {s.estimate && (
        <p>
          Created from estimate{' '}
          <Link
            to="/estimates/$estimateId"
            params={{ estimateId: s.estimate.id }}
            className="font-medium text-accent hover:underline"
          >
            {s.estimate.number}
          </Link>
        </p>
      )}
      {s.workLogs.length > 0 && (
        <p>
          Bills {s.workLogs.length} time {s.workLogs.length === 1 ? 'entry' : 'entries'} from{' '}
          {[...new Map(s.workLogs.map((w) => [w.projectId, w])).values()].map((w, i) => (
            <span key={w.projectId}>
              {i > 0 && ', '}
              <Link
                to="/projects/$projectId"
                params={{ projectId: w.projectId }}
                className="text-accent hover:underline"
              >
                {w.projectName}
              </Link>
            </span>
          ))}
        </p>
      )}
      {s.expenses.length > 0 && (
        <p>
          Bills {s.expenses.length} {s.expenses.length === 1 ? 'expense' : 'expenses'}:{' '}
          {s.expenses.map((e) => e.vendor || e.description).join(', ')}
        </p>
      )}
    </section>
  );
}
