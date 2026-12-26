import { getExportWorkLogsCsvUrl, useListWorkLogs } from '@invoice-studio/api-client';
import { createFileRoute } from '@tanstack/react-router';
import { ChevronLeft, ChevronRight, Receipt } from 'lucide-react';
import { useState } from 'react';
import { z } from 'zod';
import { Button, Select } from '@/components/ui/controls';
import { FormError } from '@/components/ui/form';
import { PageBody, PageHeader } from '@/components/ui/page';
import { CsvLink } from '@/features/export/csv-link';
import { addDays, formatDay, todayISO, weekDays, weekStart } from '@/features/work/lib';
import { Loading, useProjectOptions } from '@/features/work/shared';
import { BillWorkDialog, QuickEntry, WorkLogTable, WorkTotals } from '@/features/work/time';
import { errorMessage, unwrap } from '@/lib/api';

export const Route = createFileRoute('/time')({
  validateSearch: z.object({
    week: z
      .string()
      .regex(/^\d{4}-\d{2}-\d{2}$/)
      .optional()
      .catch(undefined),
  }),
  component: TimePage,
});

function TimePage() {
  const search = Route.useSearch();
  const navigate = Route.useNavigate();
  const monday = weekStart(search.week ?? todayISO());
  const days = weekDays(monday);
  const sunday = days[6] as string;
  const logs = useListWorkLogs({ from: monday, to: sunday, limit: 200 });
  const data = logs.data ? unwrap(logs.data) : undefined;
  const projects = useProjectOptions();
  const [billProject, setBillProject] = useState('');
  const [billing, setBilling] = useState(false);
  const thisWeek = monday === weekStart(todayISO());
  const go = (week: string | undefined) => navigate({ search: { week }, replace: true });

  return (
    <>
      <PageHeader
        title="Time"
        description="Log hours as you work. Billable time stays unbilled until you put it on an invoice."
        actions={
          <div className="flex items-center gap-2">
            <CsvLink path={getExportWorkLogsCsvUrl()} filters={{ from: monday, to: sunday }} label="Export week" />
            <Select
              aria-label="Project to bill"
              value={billProject}
              onChange={(e) => setBillProject(e.target.value)}
              className="w-56"
            >
              <option value="">Choose a project to bill</option>
              {(projects.data ?? []).map((p) => (
                <option key={p.id} value={p.id}>
                  {p.name} · {p.clientName}
                </option>
              ))}
            </Select>
            <Button variant="primary" disabled={!billProject} onClick={() => setBilling(true)}>
              <Receipt className="size-3.5" aria-hidden /> Bill unbilled work
            </Button>
          </div>
        }
      />
      <PageBody className="grid gap-5">
        <QuickEntry defaultDate={thisWeek ? todayISO() : monday} key={monday} />

        <div className="flex flex-wrap items-center justify-between gap-4">
          <div className="flex items-center gap-2">
            <Button size="icon" aria-label="Previous week" onClick={() => go(addDays(monday, -7))}>
              <ChevronLeft className="size-4" />
            </Button>
            <h2 className="text-[15px] font-semibold">
              {formatDay(monday)} – {formatDay(sunday)}
            </h2>
            <Button size="icon" aria-label="Next week" onClick={() => go(addDays(monday, 7))}>
              <ChevronRight className="size-4" />
            </Button>
            {!thisWeek && (
              <Button size="sm" variant="ghost" onClick={() => go(undefined)}>
                This week
              </Button>
            )}
          </div>
          <section aria-label="Week totals" className="text-[13px]">
            {data && <WorkTotals totals={data.totals} />}
          </section>
        </div>

        {logs.isError && <FormError>Time couldn't be loaded: {errorMessage(logs.error)}</FormError>}
        {!data ? (
          <Loading label="Loading time…" />
        ) : data.items.length === 0 ? (
          <p className="text-[13px] text-ink-muted">Nothing logged this week.</p>
        ) : (
          <WorkLogTable items={data.items} />
        )}
      </PageBody>
      {billing && billProject && (
        <BillWorkDialog
          open
          onClose={() => setBilling(false)}
          projectId={billProject}
          title={`Bill unbilled work on ${projects.data?.find((p) => p.id === billProject)?.name ?? 'this project'}`}
        />
      )}
    </>
  );
}
