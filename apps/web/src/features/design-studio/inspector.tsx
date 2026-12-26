import type { ComponentType, Issue, PropKind, Spec } from '@invoice-studio/api-client';
import { AlertTriangle, CircleX, MousePointerClick } from 'lucide-react';
import { Field, PanelSection, Range, Segmented, Select, Switch } from '@/components/ui/controls';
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
}: {
  spec: Spec;
  update: Update;
  selected: string | null;
  registry: ComponentType[];
  issues: Issue[];
  problems: { location?: string; message?: string }[];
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
