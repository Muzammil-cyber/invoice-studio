import {
  ApiError,
  getGetInvoiceQueryKey,
  getGetInvoiceSourcesQueryKey,
  type Invoice,
  updateInvoice,
} from '@invoice-studio/api-client';
import { type QueryClient, useQueryClient } from '@tanstack/react-query';
import { useCallback, useEffect, useRef, useState } from 'react';
import { errorMessage, unwrap } from '@/lib/api';
import { useDebounced } from '@/lib/use-debounced';
import { type FormState, fieldErrors, toDraftInput } from './form-state';

/** Refreshes every invoice query: lists, the dashboard summary and details. */
export function invalidateInvoices(qc: QueryClient) {
  return qc.invalidateQueries({ predicate: (q) => String(q.queryKey[0]).startsWith('/api/v1/invoices') });
}

export type SaveState = 'saved' | 'pending' | 'saving' | 'invalid' | 'failed';

/**
 * Saves a draft shortly after each change (one request at a time, always the
 * latest form). The server's response is the source of truth for totals.
 */
export function useAutosave(initial: Invoice, form: FormState) {
  const qc = useQueryClient();
  const [server, setServer] = useState(initial);
  const [state, setStateValue] = useState<SaveState>('saved');
  const stateRef = useRef<SaveState>('saved');
  const setState = useCallback((v: SaveState | ((s: SaveState) => SaveState)) => {
    stateRef.current = typeof v === 'function' ? v(stateRef.current) : v;
    setStateValue(stateRef.current);
  }, []);
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [message, setMessage] = useState<string>();
  const [lineKeys, setLineKeys] = useState<string[]>([]);

  const lastSent = useRef(JSON.stringify(toDraftInput(form).input));
  const inflight = useRef<Promise<boolean> | null>(null);
  const latest = useRef(form);
  latest.current = form;

  const save = useCallback(
    async (f: FormState): Promise<boolean> => {
      // Wait for a request already in flight, then send the newest form if it changed.
      while (inflight.current) await inflight.current;
      const { input, lineKeys: keys } = toDraftInput(f);
      const body = JSON.stringify(input);
      if (body === lastSent.current && stateRef.current !== 'failed') return stateRef.current !== 'invalid';
      const run = (async () => {
        setState('saving');
        try {
          const inv = unwrap(await updateInvoice(initial.id, input));
          lastSent.current = body;
          setServer(inv);
          setLineKeys(keys);
          setErrors({});
          setMessage(undefined);
          qc.setQueryData(getGetInvoiceQueryKey(initial.id), { data: inv, status: 200, headers: new Headers() });
          void qc.invalidateQueries({
            predicate: (q) => q.queryKey[0] === '/api/v1/invoices' || q.queryKey[0] === '/api/v1/invoices/summary',
          });
          // Removing a billed line releases its time or expense.
          void qc.invalidateQueries({ queryKey: getGetInvoiceSourcesQueryKey(initial.id) });
          setState(JSON.stringify(toDraftInput(latest.current).input) === body ? 'saved' : 'pending');
          return true;
        } catch (err) {
          lastSent.current = body;
          if (err instanceof ApiError && err.status === 422) {
            setErrors(fieldErrors(err.problem, f, keys));
            setMessage(err.problem?.errors?.length ? undefined : errorMessage(err));
            setState('invalid');
          } else {
            setMessage(errorMessage(err));
            setState('failed');
          }
          return false;
        } finally {
          inflight.current = null;
        }
      })();
      inflight.current = run;
      return run;
    },
    [initial.id, qc, setState],
  );

  // Mark as pending immediately; save after a pause in typing.
  const debounced = useDebounced(form, 700);
  useEffect(() => {
    if (JSON.stringify(toDraftInput(form).input) !== lastSent.current)
      setState((s) => (s === 'saving' ? s : 'pending'));
  }, [form, setState]);
  // biome-ignore lint/correctness/useExhaustiveDependencies: save only when the debounced form changes.
  useEffect(() => {
    void save(debounced);
  }, [debounced]);

  // Amount per row, from the last successful save.
  const amounts: Record<string, string> = {};
  lineKeys.forEach((k, i) => {
    const l = server.lines[i];
    if (l) amounts[k] = l.amount;
  });
  if (!lineKeys.length) {
    // Before the first save in this session, rows line up with the loaded invoice.
    form.lines.forEach((row, i) => {
      const l = initial.lines[i];
      if (l) amounts[row.key] = l.amount;
    });
  }

  return { server, state, errors, message, amounts, flush: () => save(latest.current) };
}
