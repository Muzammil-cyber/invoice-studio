import type { TemplateSummary } from '@invoice-studio/api-client';
import { ChevronRight, Search, X } from 'lucide-react';
import { useEffect, useId, useRef, useState } from 'react';
import { Segmented } from '@/components/ui/controls';
import { Dialog } from '@/components/ui/page';
import { cn } from '@/lib/cn';

type Filter = 'all' | 'yours' | 'templates';

/**
 * Shows the current design in one row; "Change" opens a gallery of every
 * design, so the side panel stays short however many designs there are.
 */
export function TemplatePicker({
  templates,
  templateId,
  onTemplate,
}: {
  templates: TemplateSummary[];
  templateId: string;
  onTemplate: (id: string) => void;
}) {
  const [open, setOpen] = useState(false);
  const current = templates.find((t) => t.id === templateId);
  const based = useBasedOn(templates);

  return (
    <>
      <button
        type="button"
        onClick={() => setOpen(true)}
        aria-label={`Change design (current: ${current?.name ?? 'none'})`}
        className="flex w-full min-w-0 items-center gap-2 rounded-md border border-line bg-panel px-3 py-2 text-left hover:border-line-strong"
      >
        <span className="min-w-0 flex-1">
          <span className="block truncate text-[13px] font-medium">{current?.name ?? 'Choose a design'}</span>
          {current && (
            <span className="block truncate text-[12px] text-ink-muted">
              {current.builtin
                ? 'Template'
                : based(current)
                  ? `Your design, based on ${based(current)}`
                  : 'Your design'}
            </span>
          )}
        </span>
        <span className="flex shrink-0 items-center gap-0.5 text-[12px] text-ink-muted">
          Change <ChevronRight className="size-3.5" aria-hidden />
        </span>
      </button>
      <Dialog open={open} onClose={() => setOpen(false)} title="Choose a design" className="max-w-3xl">
        {open && (
          <Gallery
            templates={templates}
            templateId={templateId}
            onPick={(id) => {
              setOpen(false);
              if (id !== templateId) onTemplate(id);
            }}
          />
        )}
      </Dialog>
    </>
  );
}

function useBasedOn(templates: TemplateSummary[]) {
  const builtinName = new Map(templates.filter((t) => t.builtin).map((t) => [t.id, t.name]));
  return (t: TemplateSummary) => (t.basedOn ? (builtinName.get(t.basedOn) ?? t.basedOn) : undefined);
}

/** Every design, searchable, with your designs and the templates kept apart. */
export function Gallery({
  templates,
  templateId,
  onPick,
}: {
  templates: TemplateSummary[];
  templateId: string;
  onPick: (id: string) => void;
}) {
  const [query, setQuery] = useState('');
  const [filter, setFilter] = useState<Filter>('all');
  const searchId = useId();
  const searchRef = useRef<HTMLInputElement>(null);
  const based = useBasedOn(templates);
  useEffect(() => searchRef.current?.focus(), []);

  const q = query.trim().toLowerCase();
  const matches = (t: TemplateSummary) =>
    !q || [t.name, t.description, based(t) ?? ''].some((s) => s.toLowerCase().includes(q));
  const yours = templates.filter((t) => !t.builtin && matches(t)).sort((a, b) => a.name.localeCompare(b.name));
  const builtins = templates.filter((t) => t.builtin && matches(t));
  const hasYours = templates.some((t) => !t.builtin);
  const showYours = hasYours && filter !== 'templates';
  const showTemplates = filter !== 'yours';
  const nothing = (!showYours || yours.length === 0) && (!showTemplates || builtins.length === 0);

  return (
    <div className="grid gap-3">
      <div className="flex flex-wrap items-center gap-2">
        <div className="relative min-w-48 flex-1">
          <label htmlFor={searchId} className="sr-only">
            Search designs
          </label>
          <Search
            className="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-ink-muted"
            aria-hidden
          />
          <input
            ref={searchRef}
            id={searchId}
            type="search"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            onKeyDown={(e) => {
              // Escape clears the search first; a second Escape closes the dialog.
              if (e.key === 'Escape' && query) {
                e.preventDefault();
                setQuery('');
              }
            }}
            placeholder="Search by name or style"
            className="h-8 w-full rounded-md border border-line bg-panel pr-8 pl-8 text-[13px] outline-none placeholder:text-ink-muted focus-visible:border-accent [&::-webkit-search-cancel-button]:hidden"
          />
          {query && (
            <button
              type="button"
              onClick={() => setQuery('')}
              aria-label="Clear search"
              className="absolute top-1/2 right-1.5 grid size-5 -translate-y-1/2 place-items-center rounded text-ink-muted hover:text-ink"
            >
              <X className="size-3.5" aria-hidden />
            </button>
          )}
        </div>
        {hasYours && (
          <Segmented<Filter>
            label="Show"
            value={filter}
            options={[
              { value: 'all', label: 'All' },
              { value: 'yours', label: 'Your designs' },
              { value: 'templates', label: 'Templates' },
            ]}
            onChange={setFilter}
          />
        )}
      </div>

      <div className="grid max-h-[60vh] gap-4 overflow-y-auto pr-1">
        {nothing && <p className="py-6 text-center text-[13px] text-ink-muted">No designs match “{query.trim()}”.</p>}
        {showYours && yours.length > 0 && (
          <Group title="Your designs">
            {yours.map((t) => (
              <Card
                key={t.id}
                t={t}
                detail={based(t) ? `Based on ${based(t)}` : 'Saved design'}
                selected={t.id === templateId}
                onPick={onPick}
              />
            ))}
          </Group>
        )}
        {showTemplates && builtins.length > 0 && (
          <Group title="Templates">
            {builtins.map((t) => (
              <Card key={t.id} t={t} detail={t.description} selected={t.id === templateId} onPick={onPick} />
            ))}
          </Group>
        )}
      </div>
    </div>
  );
}

function Group({ title, children }: { title: string; children: React.ReactNode }) {
  const id = useId();
  return (
    <section aria-labelledby={id} className="grid gap-2">
      <h3 id={id} className="text-[12px] font-medium text-ink-muted">
        {title}
      </h3>
      <div className="grid grid-cols-[repeat(auto-fill,minmax(13rem,1fr))] gap-2">{children}</div>
    </section>
  );
}

function Card({
  t,
  detail,
  selected,
  onPick,
}: {
  t: TemplateSummary;
  detail: string;
  selected: boolean;
  onPick: (id: string) => void;
}) {
  return (
    <button
      type="button"
      onClick={() => onPick(t.id)}
      aria-pressed={selected}
      className={cn(
        'min-w-0 rounded-md border px-3 py-2 text-left transition-colors',
        selected ? 'border-accent bg-accent-soft' : 'border-line bg-panel hover:border-line-strong',
      )}
    >
      <span className="block truncate text-[13px] font-medium">{t.name}</span>
      <span className="mt-0.5 line-clamp-2 text-[12px] text-ink-muted">{detail}</span>
    </button>
  );
}
