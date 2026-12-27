// Invoice editor state and its mapping to and from the API. Amounts stay as the
// strings people type; the server validates and calculates everything.
import type { Invoice, InvoiceDraftInput, Problem } from '@invoice-studio/api-client';

export type LineState = {
  key: string;
  description: string;
  details: string;
  quantity: string;
  unit: string;
  unitPrice: string;
  /**
   * Where the line came from (time entry, work group or expense), as the server
   * reported it. Sent back unchanged so unbilling can find and remove the line.
   */
  source?: string;
};
export type TaxState = { key: string; name: string; rate: string };
export type ChargeState = { key: string; name: string; amount: string; source?: string };
export type DiscountKind = 'none' | 'percent' | 'fixed';
export type TaxBase = 'after_discount' | 'before_discount';

export type FormState = {
  businessProfileId: string;
  clientId: string;
  currency: string;
  issueDate: string;
  dueDate: string;
  title: string;
  reference: string;
  /** null until edited: the server then uses the business profile's default. */
  notes: string | null;
  footer: string | null;
  templateId: string;
  discountKind: DiscountKind;
  discountValue: string;
  taxBase: TaxBase;
  lines: LineState[];
  taxes: TaxState[];
  charges: ChargeState[];
};

let counter = 0;
/** A stable key for a new row, so React keeps focus while rows move. */
export const newKey = () => `k${Date.now().toString(36)}${(counter++).toString(36)}`;

export const emptyLine = (): LineState => ({
  key: newKey(),
  description: '',
  details: '',
  quantity: '1',
  unit: '',
  unitPrice: '',
});

/** A new invoice: everything else is filled in by the server from the profile and client. */
export function newForm(init: { businessProfileId?: string; clientId?: string } = {}): FormState {
  return {
    businessProfileId: init.businessProfileId ?? '',
    clientId: init.clientId ?? '',
    currency: '',
    issueDate: '',
    dueDate: '',
    title: '',
    reference: '',
    notes: null,
    footer: null,
    templateId: '',
    discountKind: 'none',
    discountValue: '',
    taxBase: 'after_discount',
    lines: [emptyLine()],
    taxes: [],
    charges: [],
  };
}

/** The editor state for a saved draft. */
export function fromInvoice(inv: Invoice): FormState {
  return {
    businessProfileId: inv.businessProfileId,
    clientId: inv.clientId,
    currency: inv.currency,
    issueDate: inv.issueDate ?? '',
    dueDate: inv.dueDate ?? '',
    title: inv.title,
    reference: inv.reference,
    notes: inv.notes,
    footer: inv.footer,
    templateId: inv.templateId,
    discountKind: inv.discount?.kind ?? 'none',
    discountValue: inv.discount?.value ?? '',
    taxBase: inv.taxBase,
    lines: inv.lines.length
      ? inv.lines.map((l) => ({
          key: newKey(),
          description: l.description,
          details: l.details,
          quantity: l.quantity,
          unit: l.unit,
          unitPrice: l.unitPrice,
          source: l.source,
        }))
      : [emptyLine()],
    taxes: inv.taxes.map((t) => ({ key: newKey(), name: t.name, rate: t.rate })),
    charges: inv.charges.map((c) => ({ key: newKey(), name: c.name, amount: c.amount, source: c.source })),
  };
}

// A billed line is never "blank": leaving it out would release its time or
// expense while it is only being retyped. Deleting the row does that.
const isBlankLine = (l: LineState) => !l.source && !l.description.trim() && !l.details.trim() && !l.unitPrice.trim();

/**
 * The request body for a form. Untouched blank rows are left out (they aren't
 * mistakes yet); lineKeys maps each sent line back to its row for error messages.
 */
export function toDraftInput(f: FormState): { input: InvoiceDraftInput; lineKeys: string[] } {
  const sent = f.lines.filter((l) => !isBlankLine(l));
  const input: InvoiceDraftInput = {
    clientId: f.clientId,
    title: f.title.trim() || undefined,
    reference: f.reference.trim(),
    taxBase: f.taxBase,
    lines: sent.map((l) => ({
      description: l.description.trim(),
      details: l.details.trim(),
      quantity: l.quantity.trim(),
      unit: l.unit.trim(),
      unitPrice: l.unitPrice.trim(),
      ...(l.source ? { source: l.source } : {}),
    })),
    taxes: f.taxes.map((t) => ({ name: t.name.trim(), rate: t.rate.trim() })),
    charges: f.charges.map((c) => ({
      name: c.name.trim(),
      amount: c.amount.trim(),
      ...(c.source ? { source: c.source } : {}),
    })),
  };
  if (f.notes !== null) input.notes = f.notes;
  if (f.footer !== null) input.footer = f.footer;
  if (f.businessProfileId) input.businessProfileId = f.businessProfileId;
  if (f.currency) input.currency = f.currency;
  if (f.issueDate) input.issueDate = f.issueDate;
  if (f.dueDate) input.dueDate = f.dueDate;
  if (f.templateId) input.templateId = f.templateId;
  if (f.discountKind !== 'none') input.discount = { kind: f.discountKind, value: f.discountValue.trim() };
  return { input, lineKeys: sent.map((l) => l.key) };
}

/**
 * Maps problem-details field errors to editor fields: "body.lines[2].quantity"
 * becomes "lines.<row key>.quantity", "body.clientId" becomes "clientId".
 */
export function fieldErrors(problem: Problem | undefined, f: FormState, lineKeys: string[]): Record<string, string> {
  const out: Record<string, string> = {};
  for (const e of problem?.errors ?? []) {
    if (!e.location || !e.message) continue;
    const path = e.location.replace(/^body\./, '');
    const m = /^(lines|taxes|charges)\[(\d+)\](?:\.(\w+))?$/.exec(path);
    let key = path;
    if (m) {
      const [, list, idx, field] = m;
      const i = Number(idx);
      const rowKey = list === 'lines' ? lineKeys[i] : list === 'taxes' ? f.taxes[i]?.key : f.charges[i]?.key;
      if (!rowKey) continue;
      key = `${list}.${rowKey}${field ? `.${field}` : ''}`;
    }
    out[key] ??= e.message;
  }
  return out;
}

/** Moves an item up (-1) or down (+1); out-of-range moves do nothing. */
export function move<T>(items: T[], index: number, delta: -1 | 1): T[] {
  const to = index + delta;
  if (index < 0 || index >= items.length || to < 0 || to >= items.length) return items;
  const next = items.slice();
  const [item] = next.splice(index, 1);
  next.splice(to, 0, item as T);
  return next;
}

/** Replaces the item with the given key. */
export function patch<T extends { key: string }>(items: T[], key: string, changes: Partial<T>): T[] {
  return items.map((it) => (it.key === key ? { ...it, ...changes } : it));
}

/** Removes the item with the given key, keeping at least one line in the line list. */
export function removeLine(lines: LineState[], key: string): LineState[] {
  const next = lines.filter((l) => l.key !== key);
  return next.length ? next : [emptyLine()];
}
