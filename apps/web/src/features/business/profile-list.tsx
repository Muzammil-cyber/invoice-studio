import { type BusinessProfile, useListBusinessProfiles } from '@invoice-studio/api-client';
import { Link } from '@tanstack/react-router';
import { ChevronRight, LoaderCircle, Plus } from 'lucide-react';
import { useState } from 'react';
import { buttonVariants, Switch } from '@/components/ui/controls';
import { Badge, EmptyState } from '@/components/ui/page';
import { errorMessage, unwrap } from '@/lib/api';

/** The business profiles section: every profile, default first. */
export function ProfileList() {
  const [showArchived, setShowArchived] = useState(false);
  const list = useListBusinessProfiles(showArchived ? { archived: true } : undefined);
  const profiles = list.data ? unwrap(list.data) : undefined;

  const create = (
    <Link to="/settings/business/new" className={buttonVariants({ variant: 'primary' })}>
      <Plus className="size-3.5" /> New profile
    </Link>
  );

  return (
    <div className="grid max-w-3xl gap-4">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <h2 className="text-[16px] font-semibold">Business profiles</h2>
          <p className="mt-1 max-w-prose text-[13px] text-ink-muted">
            The name, address, payment details and logo printed on your invoices. Use more than one if you invoice under
            different names.
          </p>
        </div>
        {profiles && profiles.length > 0 && create}
      </div>

      {list.isPending ? (
        <LoaderCircle className="size-5 animate-spin text-ink-muted" aria-label="Loading" />
      ) : list.isError ? (
        <p role="alert" className="text-[13px] text-danger">
          Couldn’t load business profiles: {errorMessage(list.error)}
        </p>
      ) : profiles && profiles.length === 0 && !showArchived ? (
        <EmptyState title="Add your business" action={create}>
          Invoices need a sender. Add your business name, address and how clients pay you; the Design Studio previews
          with these details too.
        </EmptyState>
      ) : (
        <>
          <ul className="divide-y divide-line overflow-hidden rounded-lg border border-line bg-panel">
            {profiles?.map((p) => (
              <ProfileRow key={p.id} profile={p} />
            ))}
          </ul>
          <div className="w-fit">
            <Switch label="Show archived profiles" checked={showArchived} onChange={setShowArchived} />
          </div>
        </>
      )}
    </div>
  );
}

function ProfileRow({ profile: p }: { profile: BusinessProfile }) {
  const detail = [p.tagline, p.email].filter(Boolean).join(', ');
  return (
    <li>
      <Link
        to="/settings/business/$id"
        params={{ id: p.id }}
        className="group flex items-center gap-4 px-4 py-3 hover:bg-ink/3"
      >
        <Monogram profile={p} />
        <div className="min-w-0 flex-1">
          <div className="flex items-center gap-2">
            <span className={`truncate text-[14px] font-medium ${p.archivedAt ? 'text-ink-muted' : ''}`}>{p.name}</span>
            {p.isDefault && <Badge tone="accent">Default</Badge>}
            {p.archivedAt && <Badge>Archived</Badge>}
          </div>
          {detail && <p className="truncate text-[12px] text-ink-muted">{detail}</p>}
        </div>
        <div className="hidden text-right sm:block">
          <div className="text-[11px] text-ink-muted">Next invoice</div>
          <div className="text-[13px] tabular-nums">{p.numberExample}</div>
        </div>
        <ChevronRight className="size-4 text-ink-muted group-hover:text-ink" />
      </Link>
    </li>
  );
}

/** The logo, or the name's initials when there is none. */
function Monogram({ profile: p }: { profile: BusinessProfile }) {
  if (p.logoUrl) {
    return (
      <span className="grid size-10 shrink-0 place-items-center overflow-hidden rounded-md border border-line bg-white p-1">
        <img src={p.logoUrl} alt="" className="max-h-full max-w-full object-contain" />
      </span>
    );
  }
  const initials = p.name
    .split(/\s+/)
    .filter(Boolean)
    .slice(0, 2)
    .map((w) => w[0]?.toUpperCase())
    .join('');
  return (
    <span
      aria-hidden
      className="grid size-10 shrink-0 place-items-center rounded-md bg-accent-soft text-[13px] font-semibold text-accent"
    >
      {initials}
    </span>
  );
}
