import type { Colors, Spec, TemplateSummary } from '@invoice-studio/api-client';
import { ColorField, Field, PanelSection, Range, Segmented, Select } from '@/components/ui/controls';
import { cn } from '@/lib/cn';

export type Update = (fn: (draft: Spec) => void) => void;

const colorFields: { key: keyof Colors; label: string }[] = [
  { key: 'background', label: 'Paper' },
  { key: 'text', label: 'Text' },
  { key: 'muted', label: 'Secondary text' },
  { key: 'accent', label: 'Accent' },
  { key: 'onAccent', label: 'Text on accent' },
  { key: 'rule', label: 'Rules' },
  { key: 'surface', label: 'Tint' },
];

export function StylePanel({
  spec,
  update,
  templates,
  templateId,
  onTemplate,
  fonts,
  editingDark,
}: {
  spec: Spec;
  update: Update;
  templates: TemplateSummary[];
  templateId: string;
  onTemplate: (id: string) => void;
  fonts: string[];
  editingDark: boolean;
}) {
  const colors = editingDark && spec.variants?.dark ? spec.variants.dark.colors : spec.theme.colors;
  const setColor = (key: keyof Colors, value: string) =>
    update((d) => {
      const target = editingDark && d.variants?.dark ? d.variants.dark.colors : d.theme.colors;
      target[key] = value;
    });

  return (
    <div className="h-full overflow-y-auto">
      <PanelSection title="Template">
        <div className="grid gap-1.5">
          {templates.map((t) => (
            <button
              key={t.id}
              type="button"
              onClick={() => onTemplate(t.id)}
              aria-pressed={t.id === templateId}
              className={cn(
                'rounded-md border px-3 py-2 text-left transition-colors',
                t.id === templateId ? 'border-accent bg-accent-soft' : 'border-line bg-panel hover:border-line-strong',
              )}
            >
              <div className="text-[13px] font-medium">{t.name}</div>
              <div className="mt-0.5 line-clamp-2 text-[12px] text-ink-muted">{t.description}</div>
            </button>
          ))}
        </div>
      </PanelSection>

      <PanelSection title="Page">
        <Segmented
          label="Page size"
          value={spec.page.size}
          options={[
            { value: 'a4', label: 'A4' },
            { value: 'letter', label: 'US Letter' },
          ]}
          onChange={(v) =>
            update((d) => {
              d.page.size = v;
            })
          }
        />
      </PanelSection>

      <PanelSection title="Typography">
        <Field label="Headings">
          <Select
            value={spec.theme.fonts.heading}
            onChange={(e) =>
              update((d) => {
                d.theme.fonts.heading = e.target.value;
              })
            }
          >
            {fonts.map((f) => (
              <option key={f}>{f}</option>
            ))}
          </Select>
        </Field>
        <Field label="Body">
          <Select
            value={spec.theme.fonts.body}
            onChange={(e) =>
              update((d) => {
                d.theme.fonts.body = e.target.value;
              })
            }
          >
            {fonts.map((f) => (
              <option key={f}>{f}</option>
            ))}
          </Select>
        </Field>
        <Field label="Figures">
          <Segmented
            label="Font for figures"
            value={spec.theme.fonts.numbers ?? 'body'}
            options={[
              { value: 'body', label: 'Body font' },
              { value: 'mono', label: 'Monospaced' },
            ]}
            onChange={(v) =>
              update((d) => {
                d.theme.fonts.numbers = v;
              })
            }
          />
        </Field>
        <Field label="Text size" hint={`${spec.theme.type.base} pt`}>
          <Range
            min={7}
            max={12}
            step={0.25}
            value={spec.theme.type.base}
            onChange={(e) =>
              update((d) => {
                d.theme.type.base = Number(e.target.value);
              })
            }
          />
        </Field>
        <Field label="Heading contrast" hint={`×${spec.theme.type.scale.toFixed(2)}`}>
          <Range
            min={1.1}
            max={1.5}
            step={0.01}
            value={spec.theme.type.scale}
            onChange={(e) =>
              update((d) => {
                d.theme.type.scale = Number(e.target.value);
              })
            }
          />
        </Field>
      </PanelSection>

      <PanelSection title={editingDark ? 'Colours (dark variant)' : 'Colours'}>
        {colorFields.map((c) => (
          <ColorField key={c.key} label={c.label} value={colors[c.key]} onChange={(v) => setColor(c.key, v)} />
        ))}
      </PanelSection>
    </div>
  );
}
