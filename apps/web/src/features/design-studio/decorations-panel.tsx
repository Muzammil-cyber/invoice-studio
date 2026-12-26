import type { Decoration, Issue, Spec } from '@invoice-studio/api-client';
import { AlertTriangle, ArrowDown, ArrowUp, Circle, Minus as LineIcon, Square, Trash2 } from 'lucide-react';
import { useId } from 'react';
import { Button, ColorField, Field, PanelSection, Range, Segmented, Select } from '@/components/ui/controls';
import { TextInput } from '@/components/ui/form';
import { addDecoration, type DecorationType, moveDecoration, removeDecoration, updateDecoration } from './layout-model';
import { IconButton } from './layout-panel';
import type { Update } from './style-panel';

const typeLabels: Record<DecorationType, string> = { rect: 'Rectangle', circle: 'Circle', line: 'Line' };

const colorTokens: { value: string; label: string }[] = [
  { value: 'accent', label: 'Accent' },
  { value: 'surface', label: 'Tint' },
  { value: 'rule', label: 'Rules' },
  { value: 'muted', label: 'Secondary text' },
  { value: 'text', label: 'Text' },
  { value: 'background', label: 'Paper' },
  { value: 'onAccent', label: 'Text on accent' },
];

/**
 * Background shapes (the spec's decorations). They are drawn behind all
 * content and never hold content, so invoices still flow across pages.
 */
export function DecorationsPanel({ spec, update, issues }: { spec: Spec; update: Update; issues: Issue[] }) {
  const list = spec.decorations ?? [];
  return (
    <div>
      <PanelSection title="Background shapes">
        <p className="-mt-1.5 text-[12px] text-ink-muted">
          Shapes sit behind the invoice. Keep them faint where they overlap text, or put them in the margins.
        </p>
        <div className="flex flex-wrap gap-1.5">
          <Button size="sm" onClick={() => update((d) => void addDecoration(d, 'rect'))}>
            <Square className="size-3.5" /> Add rectangle
          </Button>
          <Button size="sm" onClick={() => update((d) => void addDecoration(d, 'circle'))}>
            <Circle className="size-3.5" /> Add circle
          </Button>
          <Button size="sm" onClick={() => update((d) => void addDecoration(d, 'line'))}>
            <LineIcon className="size-3.5" /> Add line
          </Button>
        </div>
        {list.length === 0 && <p className="m-0 text-[12px] text-ink-muted">This design has no shapes yet.</p>}
      </PanelSection>
      {list.map((dec, i) => (
        <ShapeEditor
          // biome-ignore lint/suspicious/noArrayIndexKey: shapes are positional (draw order).
          key={i}
          index={i}
          count={list.length}
          dec={dec}
          update={update}
          issues={issues.filter((is) => is.path === `decorations[${i}]` || is.path.startsWith(`decorations[${i}].`))}
        />
      ))}
    </div>
  );
}

function ShapeEditor({
  index,
  count,
  dec,
  update,
  issues,
}: {
  index: number;
  count: number;
  dec: Decoration;
  update: Update;
  issues: Issue[];
}) {
  const set = (patch: Partial<Decoration>) => update((d) => updateDecoration(d, index, patch));
  const isLine = dec.type === 'line';
  const opacity = dec.opacity ?? 1;
  const name = `Shape ${index + 1}`;
  return (
    <section aria-label={name} className="grid gap-3 border-b border-line px-4 py-4">
      <div className="flex items-center gap-1">
        <h2 className="flex-1 text-[13px] font-semibold">
          {name} <span className="font-normal text-ink-muted">· {typeLabels[dec.type]}</span>
        </h2>
        <IconButton
          label={`Move ${name} back`}
          title="Draw behind the shape before it"
          disabled={index === 0}
          onClick={() => update((d) => moveDecoration(d, index, -1))}
        >
          <ArrowUp />
        </IconButton>
        <IconButton
          label={`Move ${name} forward`}
          title="Draw in front of the shape after it"
          disabled={index === count - 1}
          onClick={() => update((d) => moveDecoration(d, index, 1))}
        >
          <ArrowDown />
        </IconButton>
        <IconButton label={`Remove ${name}`} onClick={() => update((d) => removeDecoration(d, index))}>
          <Trash2 />
        </IconButton>
      </div>
      {issues.length > 0 && (
        <ul className="m-0 grid list-none gap-1.5 p-0 text-[12px]">
          {issues.map((is) => (
            <li
              key={is.message}
              className={
                is.severity === 'error'
                  ? 'flex gap-2 rounded-md bg-danger-soft px-2.5 py-2 text-danger'
                  : 'flex gap-2 rounded-md bg-warn-soft px-2.5 py-2 text-warn'
              }
            >
              <AlertTriangle className="mt-px size-3.5 shrink-0" />
              <span>{is.message}</span>
            </li>
          ))}
        </ul>
      )}
      <div className="grid grid-cols-2 gap-2">
        <MM label="From left" value={dec.x} min={-50} max={300} onChange={(x) => set({ x })} />
        <MM label="From top" value={dec.y} min={-50} max={350} onChange={(y) => set({ y })} />
        <MM label={isLine ? 'Length' : 'Width'} value={dec.w ?? 0} min={0} max={400} onChange={(w) => set({ w })} />
        {isLine ? (
          <MM label="Angle" unit="°" value={dec.angle ?? 0} min={-360} max={360} onChange={(angle) => set({ angle })} />
        ) : (
          <MM label="Height" value={dec.h ?? 0} min={0} max={400} onChange={(h) => set({ h })} />
        )}
      </div>
      {isLine ? (
        <>
          <ColourPicker label="Colour" value={dec.stroke ?? 'rule'} onChange={(stroke) => set({ stroke })} />
          <Field label="Thickness" hint={`${dec.thickness ?? 1} pt`}>
            <Range
              min={0.25}
              max={20}
              step={0.25}
              value={dec.thickness ?? 1}
              onChange={(e) => set({ thickness: Number(e.target.value) })}
            />
          </Field>
        </>
      ) : (
        <>
          <ColourPicker label="Fill" value={dec.fill ?? ''} allowNone onChange={(fill) => set({ fill })} />
          <ColourPicker
            label="Outline"
            value={dec.stroke ?? ''}
            allowNone
            onChange={(stroke) => set({ stroke, thickness: stroke ? (dec.thickness ?? 1) : undefined })}
          />
          {dec.stroke && (
            <Field label="Outline thickness" hint={`${dec.thickness ?? 1} pt`}>
              <Range
                min={0.25}
                max={20}
                step={0.25}
                value={dec.thickness ?? 1}
                onChange={(e) => set({ thickness: Number(e.target.value) })}
              />
            </Field>
          )}
        </>
      )}
      <Field label="Opacity" hint={`${Math.round(opacity * 100)}%`}>
        <Range min={0} max={1} step={0.01} value={opacity} onChange={(e) => set({ opacity: Number(e.target.value) })} />
      </Field>
      <Field label="Pages">
        <Segmented
          label={`${name} pages`}
          value={dec.pages ?? 'all'}
          options={[
            { value: 'all', label: 'Every page' },
            { value: 'first', label: 'First page' },
          ]}
          onChange={(pages) => set({ pages: pages === 'all' ? undefined : pages })}
        />
      </Field>
    </section>
  );
}

/** A millimetre (or degree) number input. */
function MM({
  label,
  value,
  min,
  max,
  unit = 'mm',
  onChange,
}: {
  label: string;
  value: number;
  min: number;
  max: number;
  unit?: string;
  onChange: (v: number) => void;
}) {
  const id = useId();
  return (
    <div className="grid gap-1">
      <label htmlFor={id} className="text-[12px] text-ink-muted">
        {label} ({unit})
      </label>
      <TextInput
        id={id}
        type="number"
        inputMode="decimal"
        min={min}
        max={max}
        step={1}
        value={Number.isFinite(value) ? value : 0}
        onChange={(e) => {
          const n = Number(e.target.value);
          if (e.target.value !== '' && Number.isFinite(n)) onChange(Math.min(max, Math.max(min, n)));
        }}
        className="tabular-nums"
      />
    </div>
  );
}

/** A theme colour token, a custom hex colour, or (optionally) none. */
function ColourPicker({
  label,
  value,
  allowNone,
  onChange,
}: {
  label: string;
  value: string;
  allowNone?: boolean;
  onChange: (v: string | undefined) => void;
}) {
  const custom = value.startsWith('#');
  return (
    <div className="grid gap-1.5">
      <Field label={label}>
        <Select
          value={custom ? 'custom' : value}
          onChange={(e) => {
            const v = e.target.value;
            if (v === 'custom') onChange('#E8EEF7');
            else onChange(v || undefined);
          }}
        >
          {allowNone && <option value="">None</option>}
          {colorTokens.map((t) => (
            <option key={t.value} value={t.value}>
              {t.label}
            </option>
          ))}
          <option value="custom">Custom colour</option>
        </Select>
      </Field>
      {custom && <ColorField label={`${label} colour`} value={value} onChange={onChange} />}
    </div>
  );
}
