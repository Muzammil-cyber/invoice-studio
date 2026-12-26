import { useGetHealth } from '@invoice-studio/api-client';
import { createFileRoute, Link } from '@tanstack/react-router';
import { buttonVariants } from '@/components/ui/controls';
import { unwrap } from '@/lib/api';

export const Route = createFileRoute('/')({ component: Dashboard });

function Dashboard() {
  const health = useGetHealth();
  const h = health.data ? unwrap(health.data) : undefined;

  return (
    <div className="mx-auto max-w-3xl px-8 py-12">
      <h1 className="text-[22px] font-semibold">Dashboard</h1>
      <p className="mt-2 max-w-prose text-ink-muted">
        Invoiced, collected and outstanding totals appear here once invoicing ships. For now, the Design Studio is ready
        to try.
      </p>
      <Link to="/design" className={buttonVariants({ variant: 'primary', className: 'mt-6' })}>
        Open Design Studio
      </Link>

      <dl className="mt-12 grid max-w-sm grid-cols-[auto_1fr] gap-x-6 gap-y-2 border-t border-line pt-6 text-[13px]">
        <dt className="text-ink-muted">Server</dt>
        <dd>{health.isError ? 'Not reachable' : h ? (h.status === 'ok' ? 'Running' : 'Degraded') : 'Checking…'}</dd>
        <dt className="text-ink-muted">Version</dt>
        <dd>{h?.version ?? '—'}</dd>
        <dt className="text-ink-muted">Renderer</dt>
        <dd>{h?.typst ?? '—'}</dd>
      </dl>
    </div>
  );
}
