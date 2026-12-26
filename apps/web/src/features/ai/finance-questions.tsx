import { type AIFinanceAnswer, useAskAIFinance } from '@invoice-studio/api-client';
import { useState } from 'react';
import { Button } from '@/components/ui/controls';
import { FormError, TextInput } from '@/components/ui/form';
import { Badge } from '@/components/ui/page';
import { unwrap } from '@/lib/api';
import { formatMoney } from '@/lib/format';
import { aiErrorMessage } from './use-ai';

const examples = [
  'How much is outstanding right now?',
  'How much did I get paid this year?',
  'Which clients did I invoice most this year in USD?',
  'Which invoices are overdue?',
];

/** Finance Q&A. Answers are built from read-only lookups; figures that match a lookup exactly are marked checked. */
export function FinanceQuestions() {
  const [question, setQuestion] = useState('');
  const ask = useAskAIFinance();
  const [asked, setAsked] = useState<{ question: string; answer: AIFinanceAnswer }[]>([]);

  function submit(q: string) {
    if (q.trim().length < 3) return;
    ask.mutate(
      { data: { question: q } },
      {
        onSuccess: (res) => {
          setAsked((a) => [{ question: q, answer: unwrap(res) }, ...a]);
          setQuestion('');
        },
      },
    );
  }

  return (
    <div className="grid max-w-3xl gap-5">
      <form
        className="flex gap-2"
        onSubmit={(e) => {
          e.preventDefault();
          submit(question);
        }}
      >
        <TextInput
          aria-label="Your question"
          placeholder="Ask about your invoices, payments or clients"
          value={question}
          onChange={(e) => setQuestion(e.target.value)}
          maxLength={1000}
        />
        <Button type="submit" variant="primary" disabled={ask.isPending || question.trim().length < 3}>
          {ask.isPending ? 'Looking it up…' : 'Ask'}
        </Button>
      </form>
      {asked.length === 0 && (
        <div className="flex flex-wrap gap-2">
          {examples.map((q) => (
            <Button key={q} size="sm" variant="ghost" onClick={() => submit(q)} disabled={ask.isPending}>
              {q}
            </Button>
          ))}
        </div>
      )}
      {ask.isError && <FormError>{aiErrorMessage(ask.error)}</FormError>}
      {asked.map(({ question: q, answer: a }, i) => (
        // biome-ignore lint/suspicious/noArrayIndexKey: answers are only ever prepended
        <article key={asked.length - i} className="grid gap-3 rounded-lg border border-line bg-panel p-4 text-[13px]">
          <h2 className="font-semibold">{q}</h2>
          <p className="whitespace-pre-line">{a.answer}</p>
          {a.figures.length > 0 && (
            <ul className="grid gap-1" aria-label="Figures">
              {a.figures.map((f) => (
                <li key={`${f.label}${f.amount}`} className="flex items-center gap-2">
                  <span className="text-ink-muted">{f.label}</span>
                  <span className="font-medium tabular-nums">{formatMoney(f.amount, f.currency)}</span>
                  {f.verified ? (
                    <Badge tone="accent">Checked</Badge>
                  ) : (
                    <Badge tone="warn">Not checked: verify before relying on it</Badge>
                  )}
                </li>
              ))}
            </ul>
          )}
          <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1 text-[12px] text-ink-muted">
            {a.period && (
              <>
                <dt>Period</dt>
                <dd>{a.period}</dd>
              </>
            )}
            {a.currencies.length > 0 && (
              <>
                <dt>Currency</dt>
                <dd>{a.currencies.join(', ')}</dd>
              </>
            )}
            {a.assumptions.length > 0 && (
              <>
                <dt>Assumptions</dt>
                <dd>
                  <ul className="grid gap-0.5">
                    {a.assumptions.map((s) => (
                      <li key={s}>{s}</li>
                    ))}
                  </ul>
                </dd>
              </>
            )}
            {a.clients.length > 0 && (
              <>
                <dt>Clients</dt>
                <dd>{a.clients.map((c) => (c.label === c.name ? c.name : `${c.label} = ${c.name}`)).join(', ')}</dd>
              </>
            )}
            {a.toolsUsed.length > 0 && (
              <>
                <dt>Lookups</dt>
                <dd className="font-mono">{a.toolsUsed.join(', ')}</dd>
              </>
            )}
          </dl>
        </article>
      ))}
    </div>
  );
}
