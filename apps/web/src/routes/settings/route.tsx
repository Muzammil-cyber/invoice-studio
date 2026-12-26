import { createFileRoute, Link, Outlet } from '@tanstack/react-router';
import { PageHeader } from '@/components/ui/page';

// Settings layout. Each section is its own route file:
//   business.tsx  business profiles and logo
//   account.tsx   owner account and password
// Phase 4 adds ai.tsx (AI status and feature switches).
export const Route = createFileRoute('/settings')({ component: SettingsLayout });

const sections = [
  { to: '/settings/business', label: 'Business profiles' },
  { to: '/settings/account', label: 'Account' },
] as const;

function SettingsLayout() {
  return (
    <>
      <PageHeader title="Settings" />
      <div className="grid gap-8 px-8 py-6 md:grid-cols-[180px_1fr]">
        <nav aria-label="Settings sections" className="grid content-start gap-0.5">
          {sections.map((s) => (
            <Link
              key={s.to}
              to={s.to}
              className="rounded-md px-2 py-1.5 text-[13px] text-ink-muted hover:bg-ink/5 hover:text-ink data-[status=active]:bg-accent-soft data-[status=active]:font-medium data-[status=active]:text-ink"
            >
              {s.label}
            </Link>
          ))}
        </nav>
        <div className="min-w-0">
          <Outlet />
        </div>
      </div>
    </>
  );
}
