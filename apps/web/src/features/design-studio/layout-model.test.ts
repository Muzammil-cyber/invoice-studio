import type { ComponentType, Spec } from '@invoice-studio/api-client';
import { describe, expect, it } from 'vitest';
import {
  addComponent,
  addDecoration,
  cannotRemoveRow,
  findComponent,
  freeColumns,
  moveCell,
  moveComponent,
  moveDecoration,
  moveRow,
  newComponentId,
  nudgeComponent,
  removeComponent,
  removeDecoration,
  removeRow,
  setOffset,
  setSpan,
  setStyle,
  updateDecoration,
} from './layout-model';

const registry = [
  { type: 'title', required: false },
  { type: 'client', required: false },
  { type: 'meta', required: false },
  { type: 'lineItems', required: true },
  { type: 'totals', required: true },
  { type: 'notes', required: false },
] as ComponentType[];

/** Title | client in row 0; line items in row 1; notes over totals in row 2. */
function sample(): Spec {
  return {
    specVersion: 1,
    name: 'Test',
    page: { size: 'a4', margins: { top: 16, right: 16, bottom: 18, left: 16 } },
    theme: {} as Spec['theme'],
    layout: {
      columns: 12,
      gutter: 5,
      rows: [
        {
          cells: [
            { components: ['title'], span: 6 },
            { components: ['client'], span: 4, offset: 2 },
          ],
        },
        { gap: 10, cells: [{ components: ['lineItems'], span: 12 }] },
        { gap: 8, cells: [{ components: ['notes', 'totals'], span: 6 }] },
      ],
    },
    components: {
      title: { type: 'title' },
      client: { type: 'client' },
      lineItems: { type: 'lineItems' },
      notes: { type: 'notes' },
      totals: { type: 'totals' },
    },
  };
}

const ids = (s: Spec) => s.layout.rows.map((r) => r.cells.map((c) => c.components.join('+')).join(' | '));

describe('rows', () => {
  it('reorders rows and ignores moves past the ends', () => {
    const s = sample();
    moveRow(s, 2, -1);
    expect(ids(s)).toEqual(['title | client', 'notes+totals', 'lineItems']);
    moveRow(s, 0, -1);
    moveRow(s, 2, 1);
    expect(ids(s)).toEqual(['title | client', 'notes+totals', 'lineItems']);
  });

  it('removes a row with its components, but never one holding required content', () => {
    const s = sample();
    expect(removeRow(s, 0, registry)).toBeUndefined();
    expect(ids(s)).toEqual(['lineItems', 'notes+totals']);
    expect(s.components.title).toBeUndefined();
    expect(s.components.client).toBeUndefined();
    expect(removeRow(s, 0, registry)).toMatch(/line items, which every invoice needs/);
    expect(ids(s)).toEqual(['lineItems', 'notes+totals']);
  });

  it('keeps at least one row', () => {
    const s = sample();
    s.layout.rows = [{ cells: [{ components: ['title'], span: 12 }] }];
    expect(cannotRemoveRow(s, 0, registry)).toMatch(/at least one row/);
  });
});

describe('cells', () => {
  it('limits spans and offsets to the 12-column grid', () => {
    const s = sample();
    setSpan(s, 0, 0, 12); // client uses 2 + 4
    expect(s.layout.rows[0]?.cells[0]?.span).toBe(6);
    setSpan(s, 0, 1, 9); // title uses 6, client's offset 2
    expect(s.layout.rows[0]?.cells[1]?.span).toBe(4);
    setOffset(s, 0, 1, 0);
    expect(s.layout.rows[0]?.cells[1]?.offset).toBeUndefined();
    setSpan(s, 0, 1, 9);
    expect(s.layout.rows[0]?.cells[1]?.span).toBe(6);
    setSpan(s, 0, 1, 0);
    expect(s.layout.rows[0]?.cells[1]?.span).toBe(1);
    setOffset(s, 0, 1, 20);
    expect(s.layout.rows[0]?.cells[1]?.offset).toBe(5);
    expect(freeColumns(s, 0)).toBe(0);
  });

  it('swaps neighbouring cells', () => {
    const s = sample();
    moveCell(s, 0, 0, 1);
    expect(ids(s)[0]).toBe('client | title');
  });
});

describe('moving components', () => {
  it('moves a component into another cell and drops the emptied cell', () => {
    const s = sample();
    expect(moveComponent(s, 'client', { kind: 'cell', row: 2, cell: 0, index: 0 })).toBeUndefined();
    expect(ids(s)).toEqual(['title', 'lineItems', 'client+notes+totals']);
    expect(findComponent(s, 'client')).toEqual({ row: 2, cell: 0, index: 0 });
  });

  it('moves a component to a new row and drops the emptied row', () => {
    const s = sample();
    moveComponent(s, 'lineItems', { kind: 'newRow', at: 0 });
    expect(ids(s)).toEqual(['lineItems', 'title | client', 'notes+totals']);
    moveComponent(s, 'totals', { kind: 'newRow', at: 3 });
    expect(ids(s)).toEqual(['lineItems', 'title | client', 'notes', 'totals']);
  });

  it('moves a component into a new cell using the free columns', () => {
    const s = sample();
    expect(moveComponent(s, 'totals', { kind: 'newCell', row: 2 })).toBeUndefined();
    expect(ids(s)[2]).toBe('notes | totals');
    expect(s.layout.rows[2]?.cells[1]?.span).toBe(6);
    expect(moveComponent(s, 'notes', { kind: 'newCell', row: 1 })).toMatch(/row is full/);
    expect(ids(s)[2]).toBe('notes | totals');
  });

  it('nudges within a stack, then out into a row of its own', () => {
    const s = sample();
    nudgeComponent(s, 'totals', -1);
    expect(ids(s)[2]).toBe('totals+notes');
    nudgeComponent(s, 'totals', -1);
    expect(ids(s)).toEqual(['title | client', 'lineItems', 'totals', 'notes']);
    // Alone in its row: it swaps with the row above.
    nudgeComponent(s, 'totals', -1);
    expect(ids(s)).toEqual(['title | client', 'totals', 'lineItems', 'notes']);
  });
});

describe('adding and removing components', () => {
  it('adds any registry type with a free id in a new row', () => {
    const s = sample();
    expect(newComponentId(s, 'notes')).toBe('notes2');
    const id = addComponent(s, 'notes', 0);
    expect(id).toBe('notes2');
    expect(ids(s)[1]).toBe('notes2');
    expect(s.layout.rows[1]?.cells[0]?.span).toBe(12);
    expect(addComponent(s, 'meta')).toBe('meta');
    expect(s.layout.rows.at(-1)?.cells[0]).toEqual({ components: ['meta'], span: 6 });
  });

  it('removes optional components but not required ones', () => {
    const s = sample();
    expect(removeComponent(s, 'totals', registry)).toMatch(/needs the totals/);
    expect(removeComponent(s, 'title', registry)).toBeUndefined();
    expect(s.components.title).toBeUndefined();
    expect(ids(s)[0]).toBe('client');
  });
});

describe('style overrides', () => {
  it('sets and clears overrides, removing an empty style', () => {
    const s = sample();
    setStyle(s, 'notes', 'fill', 'surface');
    setStyle(s, 'notes', 'padding', 4);
    expect(s.components.notes?.style).toEqual({ fill: 'surface', padding: 4 });
    setStyle(s, 'notes', 'fill', undefined);
    setStyle(s, 'notes', 'padding', undefined);
    expect(s.components.notes?.style).toBeUndefined();
  });
});

describe('decorations', () => {
  it('adds faint shapes, edits, reorders and removes them', () => {
    const s = sample();
    const a = addDecoration(s, 'circle');
    const b = addDecoration(s, 'line');
    expect(s.decorations?.[a]).toMatchObject({ type: 'circle', fill: 'accent', opacity: 0.08 });
    expect(s.decorations?.[b]).toMatchObject({ type: 'line', stroke: 'accent' });
    updateDecoration(s, a, { opacity: 0.2, fill: '#E8EEF7' });
    expect(s.decorations?.[a]).toMatchObject({ opacity: 0.2, fill: '#E8EEF7' });
    updateDecoration(s, a, { opacity: undefined });
    expect(s.decorations?.[a]?.opacity).toBeUndefined();
    moveDecoration(s, 0, 1);
    expect(s.decorations?.map((d) => d.type)).toEqual(['line', 'circle']);
    removeDecoration(s, 0);
    removeDecoration(s, 0);
    expect(s.decorations).toBeUndefined();
  });
});
