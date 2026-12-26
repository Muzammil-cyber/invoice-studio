import type { ComponentStyle, ComponentType, Issue, PropKind, Spec } from '@invoice-studio/api-client';
import { AlertTriangle, ArrowDown, ArrowUp, CircleX, MousePointerClick, Trash2 } from 'lucide-react';
import { useState } from 'react';
import { Button, Field, PanelSection, Range, Segmented, Select, Switch } from '@/components/ui/controls';
import {
  cannotRemoveComponent,
  findComponent,
  freeColumns,
  moveComponent,
  nudgeComponent,
  removeComponent,
  setStyle,
  type Target,
} from './layout-model';
import { labelOf } from './layout-panel';
import { componentLabels } from './preview';
import type { Update } from './style-panel';

const variantLabels: Record<string, string> = {
  plain: 'Plain',
  display: 'Display',
  split: 'Split',
  band: 'Band',
  stack: 'Stacked',
  inline: 'Inline',
  cells: 'Cells',
  compact: 'Compact',
  minimal: 'Minimal',
  ruled: 'Ruled',
  striped: 'Striped',
  boxed: 'Boxed',
  table: 'Table',
};

export function Inspector({
  spec,
  update,
  selected,
  registry,
  issues,
  problems,
  onSelect,
}: {
  spec: Spec;
  update: Update;
  selected: string | null;
  registry: ComponentType[];
  issues: Issue[];
  problems: { location?: string; message?: string }[];
  onSelect: (id: string | null) => void;
}) {
  const comp = selected ? spec.components[selected] : undefined;
  const type = comp ? registry.find((r) => r.type === comp.type) : undefined;

  return (
    <div className="flex h-full flex-col overflow-y-auto">
      {!comp || !type || !selected ? (
        <div className="grid justify-items-center gap-2 px-6 py-10 text-center text-[13px] text-ink-muted">
          <MousePointerClick className="size-5" strokeWidth={1.5} />
          Select part of the invoice to change it.
        </div>
      ) : (
        <>
          <PanelSection title={componentLabels[type.type] ?? type.type}>
            <p className="-mt-1.5 text-[12px] text-ink-muted">{type.description}</p>
            {type.variants.length > 0 && (
              <Field label="Style">
                {type.variants.length <= 3 ? (
                  <Segmented
                    label="Style"
                    value={comp.variant || (type.variants[0] ?? '')}
                    options={type.variants.map((v) => ({ value: v, label: variantLabels[v] ?? v }))}
                    onChange={(v) => update((d) => setVariant(d, selected, v))}
                  />
                ) : (
                  <Select
                    value={comp.variant || type.variants[0]}
                    onChange={(e) => update((d) => setVariant(d, selected, e.target.value))}
                  >
                    {type.variants.map((v) => (
                      <option key={v} value={v}>
                        {variantLabels[v] ?? v}
                      </option>
                    ))}
                  </Select>
                )}
              </Field>
            )}
            {type.required ? (
              <p className="text-[12px] text-ink-muted">Every invoice shows this, so it can't be hidden.</p>
            ) : (
              <Switch
                label="Show on invoice"
                checked={comp.visible !== false}
                onChange={(v) =>
                  update((d) => {
                    const c = d.components[selected];
                    if (c) c.visible = v;
                  })
                }
              />
            )}
          </PanelSection>
          {Object.keys(type.props ?? {}).length > 0 && (
            <PanelSection title="Options">
              {Object.entries(type.props ?? {}).map(([key, kind]) => (
                <PropControl
                  key={key}
                  kind={kind}
                  value={comp.props?.[key] ?? kind.default}
                  onChange={(v) =>
                    update((d) => {
                      const c = d.components[selected];
                      if (c) c.props = { ...(c.props ?? {}), [key]: v };
                    })
                  }
                />
              ))}
            </PanelSection>
          )}
          <Placement spec={spec} update={update} id={selected} registry={registry} onSelect={onSelect} />
          <StyleOverrides spec={spec} update={update} id={selected} />
        </>
      )}

      <div className="mt-auto">
        <IssueList issues={issues} problems={problems} />
      </div>
    </div>
  );
}

function setVariant(d: Spec, id: string, v: string) {
  const c = d.components[id];
  if (c) c.variant = v;
}

function PropControl({ kind, value, onChange }: { kind: PropKind; value: unknown; onChange: (v: unknown) => void }) {
  if (kind.kind === 'bool') {
    return <Switch label={kind.description} checked={Boolean(value)} onChange={onChange} />;
  }
  if (kind.kind === 'enum') {
    return (
      <Field label={kind.description}>
        <Select value={String(value ?? '')} onChange={(e) => onChange(e.target.value)}>
          {(kind.values ?? []).map((v) => (
            <option key={v}>{v}</option>
          ))}
        </Select>
      </Field>
    );
  }
  const n = typeof value === 'number' ? value : Number(kind.default ?? kind.min ?? 0);
  const step = (kind.max ?? 100) - (kind.min ?? 0) > 20 ? 1 : 0.5;
  return (
    <Field label={kind.description} hint={String(n)}>
      <Range min={kind.min} max={kind.max} step={step} value={n} onChange={(e) => onChange(Number(e.target.value))} />
    </Field>
  );
}

function IssueList({ issues, problems }: { issues: Issue[]; problems: { location?: string; message?: string }[] }) {
  if (issues.length === 0 && problems.length === 0) return null;
  return (
    <PanelSection title="Checks">
      <ul className="grid gap-2 text-[12px]">
        {problems.map((p, i) => (
          // biome-ignore lint/suspicious/noArrayIndexKey: static list per render.
          <li key={`p${i}`} className="flex gap-2 rounded-md bg-danger-soft px-2.5 py-2 text-danger">
            <CircleX className="mt-px size-3.5 shrink-0" />
            <span>{p.message}</span>
          </li>
        ))}
        {issues.map((is, i) => (
          // biome-ignore lint/suspicious/noArrayIndexKey: static list per render.
          <li key={`i${i}`} className="flex gap-2 rounded-md bg-warn-soft px-2.5 py-2 text-warn">
            <AlertTriangle className="mt-px size-3.5 shrink-0" />
            <span>{is.message}</span>
          </li>
        ))}
      </ul>
    </PanelSection>
  );
}

/** Where the component sits: move it in the layout or remove it. */
function Placement({
  spec,
  update,
  id,
  registry,
  onSelect,
}: {
  spec: Spec;
  update: Update;
  id: string;
  registry: ComponentType[];
  onSelect: (id: string | null) => void;
}) {
  const [notice, setNotice] = useState<string>();
  const at = findComponent(spec, id);
  const removeReason = cannotRemoveComponent(spec, id, registry);
  const attempt = (fn: (d: Spec) => string | undefined) => {
    let reason: string | undefined;
    update((d) => {
      reason = fn(d);
    });
    setNotice(reason);
  };

  // Every place it can go, as options of one select.
  const targets: { key: string; label: string; target: Target }[] = [];
  spec.layout.rows.forEach((row, r) => {
    row.cells.forEach((cell, c) => {
      if (at && at.row === r && at.cell === c) return;
      targets.push({
        key: `cell-${r}-${c}`,
        label: `Row ${r + 1}: with ${cell.components.map((x) => labelOf(spec, x)).join(', ')}`,
        target: { kind: 'cell', row: r, cell: c },
      });
    });
    const ownCellAlone = at?.row === r && (row.cells[at.cell]?.components.length ?? 0) === 1;
    if (freeColumns(spec, r) > 0 && !ownCellAlone) {
      targets.push({ key: `new-${r}`, label: `Row ${r + 1}: in a new column`, target: { kind: 'newCell', row: r } });
    }
  });
  targets.unshift({ key: 'top', label: 'A new row at the top', target: { kind: 'newRow', at: 0 } });
  targets.push({
    key: 'bottom',
    label: 'A new row at the bottom',
    target: { kind: 'newRow', at: spec.layout.rows.length },
  });

  return (
    <PanelSection title="Placement">
      <p className="-mt-1.5 text-[12px] text-ink-muted">
        {at ? `Row ${at.row + 1} of ${spec.layout.rows.length}.` : 'Not placed in the layout.'}
      </p>
      <div className="flex gap-1.5">
        <Button size="sm" onClick={() => attempt((d) => nudgeComponent(d, id, -1))} disabled={!at}>
          <ArrowUp className="size-3.5" /> Move up
        </Button>
        <Button size="sm" onClick={() => attempt((d) => nudgeComponent(d, id, 1))} disabled={!at}>
          <ArrowDown className="size-3.5" /> Move down
        </Button>
      </div>
      <Field label="Move to">
        <Select
          value=""
          onChange={(e) => {
            const t = targets.find((x) => x.key === e.target.value);
            if (t) attempt((d) => moveComponent(d, id, t.target));
          }}
        >
          <option value="" disabled>
            Pick a place…
          </option>
          {targets.map((t) => (
            <option key={t.key} value={t.key}>
              {t.label}
            </option>
          ))}
        </Select>
      </Field>
      <Button
        variant="ghost"
        size="sm"
        className="justify-self-start text-danger hover:text-danger"
        disabled={Boolean(removeReason)}
        title={removeReason}
        onClick={() => {
          let reason: string | undefined;
          update((d) => {
            reason = removeComponent(d, id, registry);
          });
          if (reason) setNotice(reason);
          else onSelect(null);
        }}
      >
        <Trash2 className="size-3.5" /> Remove from design
      </Button>
      {removeReason && <p className="-mt-1.5 text-[12px] text-ink-muted">{removeReason}</p>}
      {notice && (
        <p role="status" className="m-0 rounded-md bg-warn-soft px-2.5 py-2 text-[12px] text-warn">
          {notice}
        </p>
      )}
    </PanelSection>
  );
}

const textColors: { value: NonNullable<ComponentStyle['color']>; label: string }[] = [
  { value: 'text', label: 'Text' },
  { value: 'muted', label: 'Secondary text' },
  { value: 'accent', label: 'Accent' },
  { value: 'onAccent', label: 'Text on accent' },
  { value: 'background', label: 'Paper' },
];

const fills: { value: NonNullable<ComponentStyle['fill']>; label: string }[] = [
  { value: 'surface', label: 'Tint' },
  { value: 'accent', label: 'Accent' },
  { value: 'rule', label: 'Rules' },
  { value: 'muted', label: 'Secondary text' },
  { value: 'text', label: 'Text' },
  { value: 'background', label: 'Paper' },
  { value: 'onAccent', label: 'Text on accent' },
];

/** Per-component overrides of the theme. Colours are theme tokens, so dark variants still apply. */
function StyleOverrides({ spec, update, id }: { spec: Spec; update: Update; id: string }) {
  const style = spec.components[id]?.style ?? {};
  const set = <K extends keyof ComponentStyle>(key: K, value: ComponentStyle[K] | undefined) =>
    update((d) => setStyle(d, id, key, value));
  const padding = style.padding ?? (style.fill ? 4 : 0);
  const scale = style.textScale ?? 1;
  return (
    <PanelSection title="Style overrides">
      <Field label="Text colour">
        <Select
          value={style.color ?? ''}
          onChange={(e) => set('color', (e.target.value || undefined) as ComponentStyle['color'])}
        >
          <option value="">From the theme</option>
          {textColors.map((c) => (
            <option key={c.value} value={c.value}>
              {c.label}
            </option>
          ))}
        </Select>
      </Field>
      <Field label="Background">
        <Select
          value={style.fill ?? ''}
          onChange={(e) => set('fill', (e.target.value || undefined) as ComponentStyle['fill'])}
        >
          <option value="">None</option>
          {fills.map((c) => (
            <option key={c.value} value={c.value}>
              {c.label}
            </option>
          ))}
        </Select>
      </Field>
      <Field label="Padding" hint={`${padding} mm`}>
        <Range min={0} max={20} step={0.5} value={padding} onChange={(e) => set('padding', Number(e.target.value))} />
      </Field>
      <Field label="Text size" hint={`${Math.round(scale * 100)}%`}>
        <Range
          min={0.7}
          max={1.6}
          step={0.05}
          value={scale}
          onChange={(e) => set('textScale', Number(e.target.value) === 1 ? undefined : Number(e.target.value))}
        />
      </Field>
      <Field label="Alignment">
        <Segmented
          label="Alignment"
          value={style.align ?? 'default'}
          options={[
            { value: 'default', label: 'Default' },
            { value: 'left', label: 'Left' },
            { value: 'center', label: 'Centre' },
            { value: 'right', label: 'Right' },
          ]}
          onChange={(v) => set('align', v === 'default' ? undefined : v)}
        />
      </Field>
      {spec.components[id]?.style && (
        <Button
          variant="ghost"
          size="sm"
          className="justify-self-start"
          onClick={() =>
            update((d) => {
              const c = d.components[id];
              if (c) delete c.style;
            })
          }
        >
          Clear overrides
        </Button>
      )}
    </PanelSection>
  );
}
