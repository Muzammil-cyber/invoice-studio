import type { ReactNode } from 'react';

/**
 * Full-screen frame for sign-in and setup: the app's name, then one sheet
 * holding the form. No sidebar: there is nothing to navigate to yet.
 */
export function AuthLayout({
  title,
  description,
  aside,
  children,
}: {
  title: string;
  description?: ReactNode;
  /** Shown above the title, e.g. the step of a multi-step flow. */
  aside?: ReactNode;
  children: ReactNode;
}) {
  return (
    <div className="min-h-dvh overflow-y-auto bg-desk px-4 py-10 sm:py-[12vh]">
      <div className="mx-auto w-full max-w-[400px]">
        <div className="mb-6 flex items-center gap-2 px-1">
          <img src="/favicon.svg" alt="" className="size-5" />
          <span className="text-[14px] font-semibold">Invoice Studio</span>
        </div>
        <main className="rounded-lg border border-line bg-panel px-6 py-7 shadow-paper sm:px-8">
          {aside && <div className="mb-3 text-[12px] text-ink-muted">{aside}</div>}
          <h1 className="text-[20px] leading-tight font-semibold">{title}</h1>
          {description && <p className="mt-1.5 text-[13px] text-ink-muted">{description}</p>}
          <div className="mt-6">{children}</div>
        </main>
      </div>
    </div>
  );
}
