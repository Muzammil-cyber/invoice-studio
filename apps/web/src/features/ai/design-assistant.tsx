import {
  type AIDesignPreview,
  type Spec,
  useCritiqueAIDesign,
  useGenerateAIDesigns,
  useModifyAIDesign,
} from '@invoice-studio/api-client';
import { Sparkles } from 'lucide-react';
import { useState } from 'react';
import { Button, Segmented, Select } from '@/components/ui/controls';
import { FormError, FormField, TextArea } from '@/components/ui/form';
import { Badge, Dialog } from '@/components/ui/page';
import { unwrap } from '@/lib/api';
import { aiErrorMessage, useAIFeature } from './use-ai';

type Mode = 'new' | 'change' | 'critique';

/**
 * "Generate with AI" in Design Studio. Every result is a proposal: a design is
 * only loaded into the editor (as unsaved changes) when the owner picks it.
 */
export function DesignAssistant({ spec, onUse }: { spec: Spec; onUse: (spec: Spec) => void }) {
  const feature = useAIFeature('design');
  const [open, setOpen] = useState(false);
  const [mode, setMode] = useState<Mode>('new');
  if (!feature.available) return null;
  return (
    <>
      <Button onClick={() => setOpen(true)}>
        <Sparkles className="size-3.5" /> Generate with AI
      </Button>
      <Dialog open={open} onClose={() => setOpen(false)} title="Design with AI" className="max-w-4xl">
        <div className="grid gap-4">
          <Segmented
            label="What to do"
            value={mode}
            onChange={setMode}
            options={[
              { value: 'new', label: 'New design' },
              { value: 'change', label: 'Change this design' },
              { value: 'critique', label: 'Critique this design' },
            ]}
          />
          {mode === 'new' && (
            <GenerateDesigns
              spec={spec}
              onUse={(s) => {
                onUse(s);
                setOpen(false);
              }}
            />
          )}
          {mode === 'change' && (
            <ChangeDesign
              spec={spec}
              onUse={(s) => {
                onUse(s);
                setOpen(false);
              }}
            />
          )}
          {mode === 'critique' && <CritiqueDesign spec={spec} />}
        </div>
      </Dialog>
    </>
  );
}

function GenerateDesigns({ spec, onUse }: { spec: Spec; onUse: (spec: Spec) => void }) {
  const [prompt, setPrompt] = useState('');
  const [variations, setVariations] = useState(2);
  const generate = useGenerateAIDesigns();
  const proposals = generate.data ? unwrap(generate.data).proposals : [];
  return (
    <div className="grid gap-4">
      <form
        className="grid gap-3"
        onSubmit={(e) => {
          e.preventDefault();
          generate.mutate({
            data: { prompt, variations, pageSize: spec.page.size === 'letter' ? 'letter' : 'a4' },
          });
        }}
      >
        <FormField label="Describe the design" help="For example: calm and minimal, a serif heading, one navy accent.">
          <TextArea value={prompt} onChange={(e) => setPrompt(e.target.value)} rows={3} maxLength={2000} />
        </FormField>
        <div className="flex items-end gap-3">
          <FormField label="Designs to propose" className="w-40">
            <Select value={variations} onChange={(e) => setVariations(Number(e.target.value))}>
              <option value={1}>1</option>
              <option value={2}>2</option>
              <option value={3}>3</option>
            </Select>
          </FormField>
          <Button type="submit" variant="primary" disabled={generate.isPending || prompt.trim().length < 3}>
            {generate.isPending ? 'Generating…' : 'Generate designs'}
          </Button>
        </div>
      </form>
      {generate.isError && <FormError>{aiErrorMessage(generate.error)}</FormError>}
      {proposals.length > 0 && (
        <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
          {proposals.map((p, i) => (
            <ProposalCard
              // biome-ignore lint/suspicious/noArrayIndexKey: proposals have no id and never reorder
              key={i}
              proposal={p}
              action={
                p.spec && (
                  <Button variant="primary" size="sm" onClick={() => p.spec && onUse({ ...p.spec, id: spec.id })}>
                    Use this design
                  </Button>
                )
              }
            />
          ))}
        </div>
      )}
    </div>
  );
}

function ChangeDesign({ spec, onUse }: { spec: Spec; onUse: (spec: Spec) => void }) {
  const [instruction, setInstruction] = useState('');
  const modify = useModifyAIDesign();
  const proposal = modify.data ? unwrap(modify.data) : undefined;
  return (
    <div className="grid gap-4">
      <form
        className="grid gap-3"
        onSubmit={(e) => {
          e.preventDefault();
          modify.mutate({ data: { spec, instruction } });
        }}
      >
        <FormField
          label="What should change?"
          help="For example: make it more minimal and use navy blue. The design you're editing, including unsaved changes, is sent."
        >
          <TextArea value={instruction} onChange={(e) => setInstruction(e.target.value)} rows={2} maxLength={2000} />
        </FormField>
        <div>
          <Button type="submit" variant="primary" disabled={modify.isPending || instruction.trim().length < 3}>
            {modify.isPending ? 'Working…' : 'Propose changes'}
          </Button>
        </div>
      </form>
      {modify.isError && <FormError>{aiErrorMessage(modify.error)}</FormError>}
      {proposal && (
        <div className="max-w-sm">
          <ProposalCard
            proposal={proposal}
            action={
              proposal.spec && (
                <Button variant="primary" size="sm" onClick={() => proposal.spec && onUse(proposal.spec)}>
                  Apply changes
                </Button>
              )
            }
          />
        </div>
      )}
    </div>
  );
}

function ProposalCard({ proposal, action }: { proposal: AIDesignPreview; action?: React.ReactNode }) {
  return (
    <article
      className="grid content-start gap-2 rounded-lg border border-line bg-panel p-3"
      aria-label="Proposed design"
    >
      {proposal.preview ? (
        <img
          alt={`Preview of ${proposal.spec?.name ?? 'the design'}`}
          className="w-full rounded border border-line bg-white"
          src={`data:image/svg+xml;charset=utf-8,${encodeURIComponent(proposal.preview)}`}
        />
      ) : (
        <div className="grid aspect-[1/1.41] place-items-center rounded border border-dashed border-line text-[12px] text-ink-muted">
          {proposal.error ? 'No design' : 'No preview'}
        </div>
      )}
      {proposal.spec && <h3 className="text-[13px] font-semibold">{proposal.spec.name}</h3>}
      {proposal.error && <p className="text-[12px] text-danger">{proposal.error}</p>}
      {proposal.rationale && <p className="text-[12px] text-ink-muted">{proposal.rationale}</p>}
      {proposal.warnings.length > 0 && (
        <ul className="grid gap-0.5 text-[12px] text-warn">
          {proposal.warnings.map((w) => (
            <li key={`${w.path}${w.message}`}>{w.message}</li>
          ))}
        </ul>
      )}
      {action && <div>{action}</div>}
    </article>
  );
}

const kindTone = { strength: 'accent', issue: 'danger', suggestion: 'neutral' } as const;

function CritiqueDesign({ spec }: { spec: Spec }) {
  const critique = useCritiqueAIDesign();
  const result = critique.data ? unwrap(critique.data) : undefined;
  return (
    <div className="grid gap-3">
      <p className="text-[13px] text-ink-muted">
        Get a short review of the design you're editing: hierarchy, type, colour, layout and print. Nothing changes.
      </p>
      <div>
        <Button variant="primary" onClick={() => critique.mutate({ data: { spec } })} disabled={critique.isPending}>
          {critique.isPending ? 'Reviewing…' : 'Critique this design'}
        </Button>
      </div>
      {critique.isError && <FormError>{aiErrorMessage(critique.error)}</FormError>}
      {result && (
        <div className="grid gap-3 text-[13px]">
          <p>{result.critique.summary}</p>
          <ul className="grid gap-2">
            {result.critique.points.map((p) => (
              <li key={`${p.kind}${p.message}`} className="flex items-start gap-2">
                <Badge tone={kindTone[p.kind]}>{p.kind}</Badge>
                <span>
                  {p.message}
                  {p.path && <span className="ml-1 font-mono text-[11px] text-ink-muted">({p.path})</span>}
                </span>
              </li>
            ))}
          </ul>
          {result.checks.length > 0 && (
            <div>
              <h3 className="text-[12px] font-semibold">The app's own checks</h3>
              <ul className="mt-1 grid gap-0.5 text-[12px] text-ink-muted">
                {result.checks.map((c) => (
                  <li key={`${c.path}${c.message}`}>{c.message}</li>
                ))}
              </ul>
            </div>
          )}
        </div>
      )}
    </div>
  );
}
