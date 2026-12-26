import {
  type AIFeatureStatus,
  type AIGeneration,
  getGetAIStatusQueryKey,
  getListAIGenerationsQueryKey,
  useListAIGenerations,
  useTestAIConnection,
  useUpdateAIFeature,
} from '@invoice-studio/api-client';
import { useQueryClient } from '@tanstack/react-query';
import { createFileRoute } from '@tanstack/react-router';
import { useState } from 'react';
import { Button, Switch } from '@/components/ui/controls';
import { FormError, FormSection } from '@/components/ui/form';
import { Badge, Dialog } from '@/components/ui/page';
import { Table, Td, Th } from '@/components/ui/table';
import { aiErrorMessage, useAIStatus } from '@/features/ai/use-ai';
import { unwrap } from '@/lib/api';

export const Route = createFileRoute('/settings/ai')({ component: AISettings });

function AISettings() {
  const { status } = useAIStatus();
  if (!status) return <p className="py-6 text-[13px] text-ink-muted">Loading…</p>;
  return (
    <div>
      <FormSection
        title="AI provider"
        description="Set on the server with environment variables. Keys are never stored in the database or shown here."
      >
        <ProviderStatus />
      </FormSection>
      <FormSection
        title="Rules"
        description="These hold for every AI feature. The app checks results before showing them to you."
      >
        <ul className="grid list-disc gap-1.5 pl-5 text-[13px]">
          {status.rules.map((r) => (
            <li key={r}>{r}</li>
          ))}
        </ul>
      </FormSection>
      {status.features.map((f) => (
        <FeatureSection key={f.key} feature={f} configured={status.configured} />
      ))}
      <section className="grid gap-3 py-6">
        <div>
          <h2 className="text-[14px] font-semibold">Recent AI requests</h2>
          <p className="mt-1 text-[13px] text-ink-muted">
            Every request sent to the AI provider: what was sent, what came back, tokens used and how long it took.
          </p>
        </div>
        <Generations />
      </section>
    </div>
  );
}

function ProviderStatus() {
  const { status } = useAIStatus();
  const test = useTestAIConnection();
  if (!status) return null;
  if (!status.configured) {
    return (
      <div className="grid gap-2 text-[13px]">
        <p>
          <Badge>Off</Badge> AI isn't set up, so every AI feature is hidden. Invoicing works the same without it.
        </p>
        <p className="text-ink-muted">
          To turn it on, set <code className="font-mono text-[12px]">AI_PROVIDER</code> to{' '}
          <code className="font-mono text-[12px]">anthropic</code> (with{' '}
          <code className="font-mono text-[12px]">AI_API_KEY</code>) or{' '}
          <code className="font-mono text-[12px]">openai-compatible</code> (with{' '}
          <code className="font-mono text-[12px]">AI_BASE_URL</code> and{' '}
          <code className="font-mono text-[12px]">AI_MODEL</code>, for example a local Ollama or LM Studio), then
          restart the server. See <code className="font-mono text-[12px]">.env.example</code>.
        </p>
      </div>
    );
  }
  const result = test.data ? unwrap(test.data) : undefined;
  return (
    <div className="grid gap-3 text-[13px]">
      <dl className="grid grid-cols-[auto_1fr] gap-x-6 gap-y-2">
        <dt className="text-ink-muted">Provider</dt>
        <dd>
          {status.provider}
          {status.provider === 'mock' && (
            <span className="ml-2">
              <Badge tone="warn">Test only: canned answers, no model</Badge>
            </span>
          )}
        </dd>
        <dt className="text-ink-muted">Model</dt>
        <dd className="font-mono text-[12px]">{status.model}</dd>
        {status.baseUrlHost && (
          <>
            <dt className="text-ink-muted">Server</dt>
            <dd className="font-mono text-[12px]">{status.baseUrlHost}</dd>
          </>
        )}
        <dt className="text-ink-muted">Limits</dt>
        <dd>
          {status.timeoutSeconds}s per request, up to {status.maxTokens.toLocaleString()} output tokens
        </dd>
      </dl>
      <div className="flex items-center gap-3">
        <Button onClick={() => test.mutate()} disabled={test.isPending}>
          {test.isPending ? 'Testing…' : 'Test connection'}
        </Button>
        {result && (
          <output className={result.ok ? 'text-accent' : 'text-danger'}>
            {result.message} ({result.durationMs} ms)
          </output>
        )}
      </div>
      {test.isError && <FormError>{aiErrorMessage(test.error)}</FormError>}
    </div>
  );
}

function FeatureSection({ feature, configured }: { feature: AIFeatureStatus; configured: boolean }) {
  const qc = useQueryClient();
  const update = useUpdateAIFeature({
    mutation: { onSuccess: () => qc.invalidateQueries({ queryKey: getGetAIStatusQueryKey() }) },
  });
  const save = (enabled: boolean, context?: Record<string, boolean>) =>
    update.mutate({ id: feature.key, data: { enabled, context } });

  return (
    <FormSection title={feature.label} description={feature.description}>
      <div className="grid gap-3">
        {configured ? (
          <Switch label={`Use ${feature.label.toLowerCase()}`} checked={feature.enabled} onChange={(v) => save(v)} />
        ) : (
          <p className="text-[13px] text-ink-muted">Available once AI is set up on the server.</p>
        )}
        {feature.context.map((c) => (
          <div key={c.key} className="grid gap-0.5">
            <Switch label={c.label} checked={c.value} onChange={(v) => save(feature.enabled, { [c.key]: v })} />
            <p className="text-[12px] text-ink-muted">{c.description}</p>
          </div>
        ))}
        {feature.skills.length > 0 && (
          <details className="text-[12px] text-ink-muted">
            <summary className="cursor-pointer">Skills loaded ({feature.skills.length})</summary>
            <ul className="mt-1 grid gap-1 pl-4">
              {feature.skills.map((s) => (
                <li key={s.name}>
                  <span className="font-mono">{s.name}</span>: {s.description}
                </li>
              ))}
            </ul>
          </details>
        )}
        {update.isError && <FormError>{aiErrorMessage(update.error)}</FormError>}
      </div>
    </FormSection>
  );
}

const outcomeTone = { ok: 'accent', invalid: 'warn', rejected: 'warn', error: 'danger' } as const;

function Generations() {
  const [cursor, setCursor] = useState<string>();
  const [open, setOpen] = useState<AIGeneration>();
  const params = { limit: 20, cursor };
  const list = useListAIGenerations(params, {
    query: { queryKey: getListAIGenerationsQueryKey(params), refetchOnWindowFocus: true },
  });
  const page = list.data ? unwrap(list.data) : undefined;
  if (!page) return <p className="text-[13px] text-ink-muted">Loading…</p>;
  if (page.items.length === 0 && !cursor) {
    return <p className="text-[13px] text-ink-muted">No AI requests yet.</p>;
  }
  return (
    <>
      <Table>
        <thead>
          <tr>
            <Th>When</Th>
            <Th>Feature</Th>
            <Th>Outcome</Th>
            <Th className="text-right">Tokens in / out</Th>
            <Th className="text-right">Time</Th>
            <Th />
          </tr>
        </thead>
        <tbody>
          {page.items.map((g) => (
            <tr key={g.id}>
              <Td className="whitespace-nowrap">{new Date(g.createdAt).toLocaleString()}</Td>
              <Td>{g.feature.replace(/_/g, ' ')}</Td>
              <Td>
                <Badge tone={outcomeTone[g.outcome]}>{g.outcome}</Badge>
                {g.error && <span className="ml-2 text-[12px] text-ink-muted">{g.error}</span>}
              </Td>
              <Td className="text-right tabular-nums">
                {g.inputTokens ?? '—'} / {g.outputTokens ?? '—'}
              </Td>
              <Td className="text-right tabular-nums">{(g.durationMs / 1000).toFixed(1)}s</Td>
              <Td className="text-right">
                <Button size="sm" variant="ghost" onClick={() => setOpen(g)}>
                  Show details
                </Button>
              </Td>
            </tr>
          ))}
        </tbody>
      </Table>
      <div className="flex gap-2">
        {cursor && (
          <Button size="sm" onClick={() => setCursor(undefined)}>
            Back to newest
          </Button>
        )}
        {page.nextCursor && (
          <Button size="sm" onClick={() => setCursor(page.nextCursor ?? undefined)}>
            Older requests
          </Button>
        )}
      </div>
      <Dialog open={!!open} onClose={() => setOpen(undefined)} title="AI request" className="max-w-3xl">
        {open && (
          <div className="grid gap-3 text-[12px]">
            <h3 className="font-semibold">Sent</h3>
            <pre className="max-h-72 overflow-auto rounded-md bg-ink/5 p-3 whitespace-pre-wrap">
              {JSON.stringify(open.request, null, 2)}
            </pre>
            <h3 className="font-semibold">Received</h3>
            <pre className="max-h-72 overflow-auto rounded-md bg-ink/5 p-3 whitespace-pre-wrap">
              {JSON.stringify(open.response, null, 2)}
            </pre>
          </div>
        )}
      </Dialog>
    </>
  );
}
