import type { ComponentType, Spec } from '@invoice-studio/api-client';
import { ArrowDown, ArrowLeft, ArrowRight, ArrowUp, Minus, Plus, Trash2 } from 'lucide-react';
import { type ReactNode, useState } from 'react';
import { Button, Field, PanelSection, Range, Segmented, Select } from '@/components/ui/controls';
import { cn } from '@/lib/cn';
import {
  addComponent,
  cannotRemoveRow,
  findComponent,
  moveCell,
  moveRow,
  removeRow,
  setCell,
  setOffset,
  setRowGap,
  setSpan,
  usedColumns,
} from './layout-model';
import { componentLabels } from './preview';
import type { Update } from './style-panel';

export const labelOf = (spec: Spec, id: string) => {
  const type = spec.components[id]?.type ?? id;
  return componentLabels[type] ?? type;
};

/**
 * Level B layout editing: the page's rows on its column grid, the selected
 * component's cell (width, indent, order, alignment, spacing) and adding
 * components. Every control is a button or input, so it all works from the
 * keyboard.
 */
export function LayoutPanel({
  spec,
  update,
  registry,
  selected,
  onSelect,
}: {
  spec: Spec;
  update: Update;
  registry: ComponentType[];
  selected: string | null;
  onSelect: (id: string | null) => void;
}) {
  const cols = spec.layout.columns;
  const at = selected ? findComponent(spec, selected) : undefined;
  const [notice, setNotice] = useState<string>();

  // Edits that can refuse report why in a status line.
  const attempt = (fn: (d: Spec) => string | undefined) => {
    let reason: string | undefined;
    update((d) => {
      reason = fn(d);
    });
    setNotice(reason);
  };

  return (
    <div>
      <PanelSection title="Rows">
        <p className="-mt-1.5 text-[12px] text-ink-muted">
          The page is a {cols}-column grid. Pick a block to select what's in it.
        </p>
        <ol aria-label="Layout rows" className="m-0 grid list-none gap-2.5 p-0">
          {spec.layout.rows.map((row, r) => {
            const removeReason = cannotRemoveRow(spec, r, registry);
            return (
              // biome-ignore lint/suspicious/noArrayIndexKey: rows have no ids; they are positional.
              <li key={r} className="grid gap-1">
                <div className="flex items-center gap-1 text-[12px] text-ink-muted">
                  <span className="flex-1">Row {r + 1}</span>
                  <IconButton
                    label={`Move row ${r + 1} up`}
                    disabled={r === 0}
                    onClick={() => update((d) => moveRow(d, r, -1))}
                  >
                    <ArrowUp />
                  </IconButton>
                  <IconButton
                    label={`Move row ${r + 1} down`}
                    disabled={r === spec.layout.rows.length - 1}
                    onClick={() => update((d) => moveRow(d, r, 1))}
                  >
                    <ArrowDown />
                  </IconButton>
                  <IconButton
                    label={`Remove row ${r + 1}`}
                    title={removeReason ?? 'Remove this row and what is in it'}
                    disabled={Boolean(removeReason)}
                    onClick={() => {
                      if (at?.row === r) onSelect(null);
                      attempt((d) => removeRow(d, r, registry));
                    }}
                  >
                    <Trash2 />
                  </IconButton>
                </div>
                <div
                  className="grid gap-[3px] rounded-md bg-ink/5 p-[3px]"
                  style={{ gridTemplateColumns: `repeat(${cols}, minmax(0, 1fr))` }}
                >
                  {(() => {
                    let x = 1;
                    return row.cells.map((cell, c) => {
                      x += cell.offset ?? 0;
                      const start = x;
                      x += cell.span;
                      const active = at?.row === r && at.cell === c;
                      const first = cell.components[0] ?? null;
                      return (
                        <button
                          // biome-ignore lint/suspicious/noArrayIndexKey: cells are positional.
                          key={c}
                          type="button"
                          aria-pressed={active}
                          aria-label={`Row ${r + 1}, ${cell.components.map((id) => labelOf(spec, id)).join(' and ')}, ${cell.span} of ${cols} columns`}
                          onClick={() => onSelect(first)}
                          style={{ gridColumn: `${start} / span ${cell.span}` }}
                          className={cn(
                            'min-h-9 min-w-0 rounded-[4px] border px-1.5 py-1 text-left text-[11px] leading-tight transition-colors',
                            active
                              ? 'border-accent bg-accent-soft text-ink'
                              : 'border-line bg-panel text-ink-muted hover:border-line-strong hover:text-ink',
                          )}
                        >
                          {cell.components.map((id) => (
                            <span
                              key={id}
                              className={cn(
                                'block truncate',
                                spec.components[id]?.visible === false && 'line-through opacity-60',
                                id === selected && 'font-semibold text-ink',
                              )}
                            >
                              {labelOf(spec, id)}
                            </span>
                          ))}
                        </button>
                      );
                    });
                  })()}
                </div>
              </li>
            );
          })}
        </ol>
        {notice && (
          <p role="status" className="m-0 rounded-md bg-warn-soft px-2.5 py-2 text-[12px] text-warn">
            {notice}
          </p>
        )}
      </PanelSection>

      {at && selected && <CellSection spec={spec} update={update} row={at.row} cell={at.cell} selected={selected} />}

      <AddComponent
        registry={registry}
        onAdd={(type) => {
          let id = '';
          update((d) => {
            id = addComponent(d, type, at?.row);
          });
          setNotice(undefined);
          onSelect(id);
        }}
        where={at ? `below row ${at.row + 1}` : 'at the bottom'}
      />
    </div>
  );
}

function CellSection({
  spec,
  update,
  row,
  cell,
  selected,
}: {
  spec: Spec;
  update: Update;
  row: number;
  cell: number;
  selected: string;
}) {
  const cols = spec.layout.columns;
  const r = spec.layout.rows[row];
  const c = r?.cells[cell];
  if (!r || !c) return null;
  const offset = c.offset ?? 0;
  const room = cols - usedColumns(r, cell);
  return (
    <PanelSection title={`Cell with ${labelOf(spec, selected)}`}>
      <Stepper
        label="Width"
        value={c.span}
        unit={`of ${cols} columns`}
        min={1}
        max={room - offset}
        onChange={(v) => update((d) => setSpan(d, row, cell, v))}
      />
      <Stepper
        label="Empty columns before"
        value={offset}
        unit={offset === 1 ? 'column' : 'columns'}
        min={0}
        max={room - c.span}
        onChange={(v) => update((d) => setOffset(d, row, cell, v))}
      />
      {r.cells.length > 1 && (
        <div className="flex items-center justify-between text-[12px] text-ink-muted">
          Position in row
          <span className="flex gap-1">
            <IconButton
              label="Move cell left"
              disabled={cell === 0}
              onClick={() => update((d) => moveCell(d, row, cell, -1))}
            >
              <ArrowLeft />
            </IconButton>
            <IconButton
              label="Move cell right"
              disabled={cell === r.cells.length - 1}
              onClick={() => update((d) => moveCell(d, row, cell, 1))}
            >
              <ArrowRight />
            </IconButton>
          </span>
        </div>
      )}
      <Field label="Vertical alignment">
        <Segmented
          label="Vertical alignment"
          value={c.align ?? 'top'}
          options={[
            { value: 'top', label: 'Top' },
            { value: 'bottom', label: 'Bottom' },
          ]}
          onChange={(v) => update((d) => setCell(d, row, cell, { align: v }))}
        />
      </Field>
      {c.components.length > 1 && (
        <Field label="Space between stacked parts" hint={`${c.gap ?? 8} mm`}>
          <Range
            min={0}
            max={40}
            step={1}
            value={c.gap ?? 8}
            onChange={(e) => update((d) => setCell(d, row, cell, { gap: Number(e.target.value) }))}
          />
        </Field>
      )}
      {row > 0 && (
        <Field label={`Space above row ${row + 1}`} hint={`${r.gap ?? 10} mm`}>
          <Range
            min={0}
            max={60}
            step={1}
            value={r.gap ?? 10}
            onChange={(e) => update((d) => setRowGap(d, row, Number(e.target.value)))}
          />
        </Field>
      )}
    </PanelSection>
  );
}

function AddComponent({
  registry,
  onAdd,
  where,
}: {
  registry: ComponentType[];
  onAdd: (type: string) => void;
  where: string;
}) {
  const [type, setType] = useState(registry[0]?.type ?? '');
  const desc = registry.find((t) => t.type === type)?.description;
  return (
    <PanelSection title="Add a component">
      <Field label="Component">
        <Select value={type} onChange={(e) => setType(e.target.value)}>
          {registry.map((t) => (
            <option key={t.type} value={t.type}>
              {componentLabels[t.type] ?? t.type}
            </option>
          ))}
        </Select>
      </Field>
      {desc && <p className="-mt-1.5 text-[12px] text-ink-muted">{desc}</p>}
      <Button onClick={() => type && onAdd(type)}>
        <Plus className="size-3.5" /> Add {(componentLabels[type] ?? type).toLowerCase()} {where}
      </Button>
    </PanelSection>
  );
}

export function IconButton({
  label,
  title,
  disabled,
  onClick,
  children,
}: {
  label: string;
  title?: string;
  disabled?: boolean;
  onClick: () => void;
  children: ReactNode;
}) {
  return (
    <Button
      variant="ghost"
      size="icon"
      aria-label={label}
      title={title ?? label}
      disabled={disabled}
      onClick={onClick}
      className="size-6 [&_svg]:size-3.5"
    >
      {children}
    </Button>
  );
}

export function Stepper({
  label,
  value,
  unit,
  min,
  max,
  onChange,
}: {
  label: string;
  value: number;
  unit: string;
  min: number;
  max: number;
  onChange: (v: number) => void;
}) {
  return (
    // biome-ignore lint/a11y/useSemanticElements: a labelled group of two buttons and a live value.
    <div role="group" aria-label={label} className="flex items-center justify-between gap-2 text-[12px] text-ink-muted">
      <span>{label}</span>
      <span className="flex items-center gap-1">
        <IconButton
          label={`Decrease ${label.toLowerCase()}`}
          disabled={value <= min}
          onClick={() => onChange(value - 1)}
        >
          <Minus />
        </IconButton>
        <output aria-live="polite" className="min-w-[4.5rem] text-center text-ink tabular-nums">
          {value} <span className="text-ink-muted">{unit}</span>
        </output>
        <IconButton
          label={`Increase ${label.toLowerCase()}`}
          disabled={value >= max}
          onClick={() => onChange(value + 1)}
        >
          <Plus />
        </IconButton>
      </span>
    </div>
  );
}
