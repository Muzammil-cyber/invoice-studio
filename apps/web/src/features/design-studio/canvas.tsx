import type { Element, PageSize, PreviewOutputBody, Spec } from '@invoice-studio/api-client';
import { useEffect, useMemo, useRef, useState } from 'react';
import { cn } from '@/lib/cn';
import { componentLabels } from './preview';

const PX_PER_PT = 96 / 72;

/** Measures the width available for the page, for "fit" zoom. */
export function useFitZoom(pageWidthPt: number | undefined) {
  const ref = useRef<HTMLDivElement>(null);
  const [fit, setFit] = useState(1);
  useEffect(() => {
    const el = ref.current;
    if (!el || !pageWidthPt) return;
    // Always reserve the scrollbar's space. Otherwise a page that only just
    // needs a scrollbar loops: the scrollbar narrows the desk, the page zooms
    // out and fits, the scrollbar goes, the page zooms back in, and it shakes.
    el.style.scrollbarGutter = 'stable';
    const ro = new ResizeObserver(([entry]) => {
      if (!entry) return;
      const available = entry.contentRect.width - 96;
      setFit(Math.max(0.3, Math.min(1.4, available / (pageWidthPt * PX_PER_PT))));
    });
    ro.observe(el);
    return () => ro.disconnect();
  }, [pageWidthPt]);
  return { ref, fit };
}

export function Canvas({
  preview,
  spec,
  zoom,
  selected,
  onSelect,
}: {
  preview: PreviewOutputBody;
  spec: Spec;
  zoom: number;
  selected: string | null;
  onSelect: (id: string | null) => void;
}) {
  return (
    // Clicking the desk (outside any component) clears the selection.
    // biome-ignore lint/a11y/noStaticElementInteractions: pointer convenience; selection is also available from the inspector.
    // biome-ignore lint/a11y/useKeyWithClickEvents: as above.
    <div className="flex flex-col items-center gap-8 py-10" onClick={() => onSelect(null)}>
      {preview.pages.map((svg, i) => (
        <Page
          // biome-ignore lint/suspicious/noArrayIndexKey: pages are positional.
          key={i}
          svg={svg}
          number={i + 1}
          total={preview.pages.length}
          size={preview.pageSize}
          scale={zoom * PX_PER_PT}
          elements={preview.elements.filter((e) => e.page === i + 1)}
          spec={spec}
          selected={selected}
          onSelect={onSelect}
        />
      ))}
    </div>
  );
}

function Page({
  svg,
  number,
  total,
  size,
  scale,
  elements,
  spec,
  selected,
  onSelect,
}: {
  svg: string;
  number: number;
  total: number;
  size: PageSize;
  scale: number;
  elements: Element[];
  spec: Spec;
  selected: string | null;
  onSelect: (id: string | null) => void;
}) {
  // Shown as an <img>: the SVG can never run scripts or touch the app's DOM.
  const url = useMemo(() => URL.createObjectURL(new Blob([svg], { type: 'image/svg+xml' })), [svg]);
  useEffect(() => () => URL.revokeObjectURL(url), [url]);

  const width = size.width * scale;
  const height = size.height * scale;

  return (
    <figure className="grid gap-2">
      <div className="relative bg-white shadow-paper" style={{ width, height }}>
        <img
          src={url}
          alt={`Page ${number} of ${total}`}
          className="absolute inset-0 size-full select-none"
          draggable={false}
        />
        {elements.map((el) => {
          const type = spec.components[el.id]?.type ?? el.id;
          const isSelected = selected === el.id;
          return (
            <button
              key={`${el.id}-${el.page}`}
              type="button"
              aria-label={`Select ${componentLabels[type] ?? type}`}
              aria-pressed={isSelected}
              onClick={(e) => {
                e.stopPropagation();
                onSelect(el.id);
              }}
              className={cn(
                'group absolute rounded-[2px] outline-offset-[3px]',
                isSelected
                  ? 'outline-2 outline-accent outline-solid'
                  : 'hover:outline-1 hover:outline-accent/60 hover:outline-dashed',
              )}
              style={{
                left: el.x * scale,
                top: el.y * scale,
                width: el.width * scale,
                height: Math.max(el.height * scale, 6),
              }}
            >
              <span
                className={cn(
                  'pointer-events-none absolute -top-6 left-0 rounded bg-accent px-1.5 py-0.5 text-[11px] font-medium whitespace-nowrap text-accent-ink',
                  isSelected ? 'block' : 'hidden group-hover:block',
                )}
              >
                {componentLabels[type] ?? type}
              </span>
            </button>
          );
        })}
      </div>
      {total > 1 && (
        <figcaption className="text-center text-[12px] text-ink-muted">
          Page {number} of {total}
        </figcaption>
      )}
    </figure>
  );
}
