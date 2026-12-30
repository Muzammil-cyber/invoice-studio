import { createFileRoute, Link } from '@tanstack/react-router';
import type { ReactNode } from 'react';
import { PageBody, PageHeader } from '@/components/ui/page';

export const Route = createFileRoute('/guide')({ component: Guide });

function Step({ title, children }: { title: string; children: ReactNode }) {
  return (
    <li className="grid gap-1">
      <h2 className="text-[14px] font-semibold">{title}</h2>
      <div className="grid gap-1 text-[13px] text-ink-muted">{children}</div>
    </li>
  );
}

const A = 'text-ink underline';

function Guide() {
  return (
    <>
      <PageHeader
        title="Set up a project once"
        description="Where each detail belongs, so you never type it twice. No AI needed."
      />
      <PageBody>
        <ol className="grid max-w-2xl list-decimal gap-6 pl-5">
          <Step title="Enter your bank details once">
            <p>
              On{' '}
              <Link to="/accounts" className={A}>
                Accounts
              </Link>
              , add each account with its details for getting paid. Then pick the account under Settings → Business
              profiles → Getting paid. Invoices print its details, and payments you record go into it. If a client paid
              elsewhere, pick that account on the payment.
            </p>
          </Step>
          <Step title="Add the client">
            <p>
              On{' '}
              <Link to="/clients" className={A}>
                Clients
              </Link>
              , enter contact details, currency and the usual payment terms. Projects and invoices start from these.
            </p>
          </Step>
          <Step title="Create the project">
            <p>
              On{' '}
              <Link to="/projects" className={A}>
                Projects
              </Link>
              , choose the client and set the hourly rate. Fill in payment terms only if this project differs from the
              client.
            </p>
            <p>
              Attach the signed contract in the same form. It is filed under Contracts with the project's client and
              dates, so you don't create it separately.
            </p>
          </Step>
          <Step title="Choose how it is billed">
            <p>
              Under <em>Billing</em>, pick hours you log or a fixed amount, and how often: every 5 days, 2 weeks, 4
              weeks, month and so on. That is the recurring schedule; don't make another one under Invoices → Recurring.
            </p>
          </Step>
          <Step title="Log your time">
            <p>
              For hourly projects, add entries on the project page or under Time. The next draft collects everything not
              billed yet. If nothing was logged, no draft is made.
            </p>
          </Step>
          <Step title="Review and issue">
            <p>
              Scheduled invoices are always drafts. Check them under Invoices, then issue them. Nothing is sent by
              itself.
            </p>
          </Step>
          <Step title="Change something later">
            <p>
              Edit the project. A new amount, frequency or payment term applies to future drafts, not to ones already
              made. Pausing the project pauses its billing.
            </p>
          </Step>
        </ol>
      </PageBody>
    </>
  );
}
