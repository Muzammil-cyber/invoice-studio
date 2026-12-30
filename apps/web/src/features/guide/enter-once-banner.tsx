import { Link } from '@tanstack/react-router';
import { X } from 'lucide-react';
import { useState } from 'react';
import { Button, buttonVariants } from '@/components/ui/controls';

const key = 'guide.enter-once.dismissed';

// Storage can be unavailable (private windows); the banner then just shows.
const dismissed = () => {
  try {
    return localStorage.getItem(key) === '1';
  } catch {
    return false;
  }
};

/** Dashboard pointer to the guide, until the owner closes it. */
export function EnterOnceBanner() {
  const [hidden, setHidden] = useState(dismissed);
  if (hidden) return null;
  return (
    <aside
      aria-label="Getting started with projects"
      className="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-line bg-accent-soft px-4 py-3 text-[13px]"
    >
      <p>
        <strong>Type things once.</strong> Set a project's rate, payment terms and billing on the project, and its
        invoices follow.
      </p>
      <span className="flex items-center gap-2">
        <Link to="/guide" className={buttonVariants({ size: 'sm' })}>
          Learn more
        </Link>
        <Button
          size="sm"
          variant="ghost"
          aria-label="Hide this message"
          onClick={() => {
            try {
              localStorage.setItem(key, '1');
            } catch {
              // Hidden for this visit only.
            }
            setHidden(true);
          }}
        >
          <X className="size-3.5" aria-hidden />
        </Button>
      </span>
    </aside>
  );
}
