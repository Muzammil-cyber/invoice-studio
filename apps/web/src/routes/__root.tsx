import type { QueryClient } from '@tanstack/react-query';
import { createRootRouteWithContext, Link, Outlet, redirect, useLocation, useRouter } from '@tanstack/react-router';
import {
  Briefcase,
  ChartColumn,
  Clock,
  FileSignature,
  FileSpreadsheet,
  FileText,
  Landmark,
  LayoutDashboard,
  LogOut,
  type LucideIcon,
  Monitor,
  Moon,
  Palette,
  Receipt,
  Settings,
  Sparkles,
  Sun,
  Users,
  Wallet,
} from 'lucide-react';
import { useEffect, useRef } from 'react';
import { Button } from '@/components/ui/controls';
import { useAIStatus } from '@/features/ai/use-ai';
import { authRedirect, isAuthPage } from '@/features/auth/guard';
import { authStatusQuery, useAuthStatus, useSignOut } from '@/features/auth/session';
import { cn } from '@/lib/cn';
import { type ThemePref, useTheme } from '@/lib/theme';

export const Route = createRootRouteWithContext<{ queryClient: QueryClient }>()({
  // Every page needs setup done and a signed-in owner, except the sign-in and
  // setup pages themselves (see features/auth/guard.ts).
  beforeLoad: async ({ context, location }) => {
    const status = await context.queryClient.ensureQueryData(authStatusQuery);
    const target = authRedirect(status, location.pathname, location.href);
    if (target) throw redirect(target);
  },
  component: Root,
  errorComponent: ServerUnavailable,
  notFoundComponent: () => (
    <div className="grid h-full place-items-center text-ink-muted">This page does not exist.</div>
  ),
});

// ai: shown only when the server has an AI provider configured (AI is optional).
type NavItem = { to?: string; label: string; icon: LucideIcon; phase?: string; ai?: boolean };

// Items without a route are listed so the shape of the app is visible; they
// open as each phase ships.
const nav: { group: string; items: NavItem[] }[] = [
  { group: 'Overview', items: [{ to: '/', label: 'Dashboard', icon: LayoutDashboard }] },
  {
    group: 'Workspace',
    items: [
      { to: '/invoices', label: 'Invoices', icon: FileText },
      { to: '/clients', label: 'Clients', icon: Users },
      { to: '/payments', label: 'Payments', icon: Receipt },
    ],
  },
  {
    group: 'Work',
    items: [
      { to: '/projects', label: 'Projects', icon: Briefcase },
      { to: '/time', label: 'Time', icon: Clock },
      { to: '/expenses', label: 'Expenses', icon: Wallet },
      { to: '/estimates', label: 'Estimates', icon: FileSpreadsheet },
      { to: '/contracts', label: 'Contracts', icon: FileSignature },
    ],
  },
  {
    group: 'Finance',
    items: [
      { to: '/accounts', label: 'Money & accounts', icon: Landmark },
      { to: '/reports', label: 'Reports', icon: ChartColumn },
      { to: '/ask', label: 'Ask AI', icon: Sparkles, ai: true },
    ],
  },
  { group: 'Create', items: [{ to: '/design', label: 'Design Studio', icon: Palette }] },
  { group: 'Configuration', items: [{ to: '/settings', label: 'Settings', icon: Settings }] },
];

function Root() {
  const { pathname } = useLocation();
  return isAuthPage(pathname) ? <Outlet /> : <AppShell />;
}

function ServerUnavailable() {
  const router = useRouter();
  return (
    <div className="grid min-h-dvh place-items-center bg-desk px-4">
      <div className="max-w-sm">
        <h1 className="text-[16px] font-semibold">Could not reach Invoice Studio</h1>
        <p className="mt-1 text-[13px] text-ink-muted">
          The server didn't respond. Check that it is running, then try again.
        </p>
        <Button className="mt-4" onClick={() => router.invalidate()}>
          Try again
        </Button>
      </div>
    </div>
  );
}

function AppShell() {
  const ai = useAIStatus().status?.configured ?? false;
  const { pathname } = useLocation();
  const navRef = useRef<HTMLElement>(null);
  // On short windows the nav scrolls; keep the current page's link in view.
  // biome-ignore lint/correctness/useExhaustiveDependencies: runs when the page (or the AI link) changes
  useEffect(() => {
    navRef.current?.querySelector('[aria-current="page"]')?.scrollIntoView?.({ block: 'nearest' });
  }, [pathname, ai]);
  return (
    <div className="flex h-dvh overflow-hidden">
      <aside className="flex w-56 shrink-0 flex-col border-r border-line bg-chrome">
        <div className="flex h-12 items-center gap-2 px-4">
          <img src="/favicon.svg" alt="" className="size-5" />
          <span className="text-[14px] font-semibold">Invoice Studio</span>
        </div>
        <nav ref={navRef} className="flex-1 overflow-y-auto px-2 pb-4">
          {nav.map((g) => (
            <div key={g.group} className="mt-3">
              <div className="px-2 pb-0.5 text-[11px] font-medium text-ink-muted">{g.group}</div>
              {g.items
                .filter((item) => !item.ai || ai)
                .map((item) =>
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
        <OwnerMenu />
        <ThemeSwitch />
      </aside>
      <main className="relative min-h-0 min-w-0 flex-1 overflow-y-auto">
        <Outlet />
      </main>
    </div>
  );
}

function OwnerMenu() {
  const { data } = useAuthStatus();
  const signOut = useSignOut();
  const name = data?.owner?.name ?? '';
  return (
    <div className="flex items-center gap-2 border-t border-line py-2 pr-2 pl-4">
      <Link
        to="/settings/account"
        title="Account settings"
        className="min-w-0 flex-1 truncate rounded text-[13px] font-medium text-ink hover:underline"
      >
        {name}
      </Link>
      <Button
        variant="ghost"
        size="sm"
        onClick={() => signOut.mutate()}
        disabled={signOut.isPending}
        className="text-[12px]"
      >
        <LogOut className="size-3.5" aria-hidden />
        Sign out
      </Button>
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
