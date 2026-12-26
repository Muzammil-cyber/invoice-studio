import type { QueryClient } from '@tanstack/react-query';
import { createRootRouteWithContext, Link, Outlet } from '@tanstack/react-router';
import {
  FileText,
  Landmark,
  LayoutDashboard,
  type LucideIcon,
  Monitor,
  Moon,
  Palette,
  Receipt,
  Settings,
  Sun,
  Users,
} from 'lucide-react';
import { cn } from '@/lib/cn';
import { type ThemePref, useTheme } from '@/lib/theme';

export const Route = createRootRouteWithContext<{ queryClient: QueryClient }>()({
  component: AppShell,
  notFoundComponent: () => (
    <div className="grid h-full place-items-center text-ink-muted">This page does not exist.</div>
  ),
});

type NavItem = { to?: string; label: string; icon: LucideIcon; phase?: string };

// Items without a route are listed so the shape of the app is visible; they
// open as each phase ships.
const nav: { group: string; items: NavItem[] }[] = [
  { group: 'Overview', items: [{ to: '/', label: 'Dashboard', icon: LayoutDashboard }] },
  {
    group: 'Workspace',
    items: [
      { label: 'Invoices', icon: FileText, phase: 'Phase 2' },
      { label: 'Clients', icon: Users, phase: 'Phase 1' },
      { label: 'Payments', icon: Receipt, phase: 'Phase 2' },
    ],
  },
  { group: 'Finance', items: [{ label: 'Money & accounts', icon: Landmark, phase: 'Phase 5' }] },
  { group: 'Create', items: [{ to: '/design', label: 'Design Studio', icon: Palette }] },
  { group: 'Configuration', items: [{ label: 'Settings', icon: Settings, phase: 'Phase 1' }] },
];

function AppShell() {
  return (
    <div className="flex h-dvh overflow-hidden">
      <aside className="flex w-56 shrink-0 flex-col border-r border-line bg-chrome">
        <div className="flex h-12 items-center gap-2 px-4">
          <img src="/favicon.svg" alt="" className="size-5" />
          <span className="text-[14px] font-semibold">Invoice Studio</span>
        </div>
        <nav className="flex-1 overflow-y-auto px-2 pb-4">
          {nav.map((g) => (
            <div key={g.group} className="mt-4">
              <div className="px-2 pb-1 text-[11px] font-medium text-ink-muted">{g.group}</div>
              {g.items.map((item) =>
                item.to ? (
                  <Link
                    key={item.label}
                    to={item.to}
                    activeOptions={{ exact: item.to === '/' }}
                    className="flex h-8 items-center gap-2.5 rounded-md px-2 text-[13px] text-ink-muted hover:bg-ink/5 hover:text-ink data-[status=active]:bg-accent-soft data-[status=active]:font-medium data-[status=active]:text-ink"
                  >
                    <item.icon className="size-4" strokeWidth={1.75} />
                    {item.label}
                  </Link>
                ) : (
                  <div
                    key={item.label}
                    title={`Arrives in ${item.phase}`}
                    className="flex h-8 cursor-default items-center gap-2.5 rounded-md px-2 text-[13px] text-ink-muted/55"
                  >
                    <item.icon className="size-4" strokeWidth={1.75} />
                    <span className="flex-1">{item.label}</span>
                    <span className="text-[11px]">{item.phase}</span>
                  </div>
                ),
              )}
            </div>
          ))}
        </nav>
        <ThemeSwitch />
      </aside>
      <main className="min-h-0 min-w-0 flex-1 overflow-y-auto">
        <Outlet />
      </main>
    </div>
  );
}

function ThemeSwitch() {
  const { pref, setPref } = useTheme();
  const options: { value: ThemePref; icon: LucideIcon; label: string }[] = [
    { value: 'light', icon: Sun, label: 'Light' },
    { value: 'system', icon: Monitor, label: 'Match system' },
    { value: 'dark', icon: Moon, label: 'Dark' },
  ];
  return (
    <div className="flex items-center justify-between border-t border-line px-4 py-3">
      <span className="text-[12px] text-ink-muted">Theme</span>
      <fieldset aria-label="App theme" className="m-0 flex min-w-0 rounded-md border border-line bg-panel p-0.5">
        {options.map((o) => (
          <label
            key={o.value}
            title={o.label}
            className={cn(
              'grid size-6 cursor-pointer place-items-center rounded text-ink-muted has-focus-visible:outline-2 has-focus-visible:outline-accent',
              pref === o.value ? 'bg-ink text-chrome' : 'hover:text-ink',
            )}
          >
            <input
              type="radio"
              className="sr-only"
              name="app-theme"
              value={o.value}
              checked={pref === o.value}
              onChange={() => setPref(o.value)}
              aria-label={o.label}
            />
            <o.icon className="size-3.5" aria-hidden />
          </label>
        ))}
      </fieldset>
    </div>
  );
}
