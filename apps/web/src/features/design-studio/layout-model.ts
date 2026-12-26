import type { Cell, ComponentStyle, ComponentType, Decoration, Row, Spec } from '@invoice-studio/api-client';

/**
 * Level B editing of a design's layout grid, components, style overrides and
 * background shapes. Every function edits a draft spec in place (Design Studio
 * hands them a clone) and keeps the layout valid: no empty cells or rows, and
 * cells that fit the grid. Functions that can refuse return a reason instead.
 */

export type Place = { row: number; cell: number; index: number };

/** Where a component is in the layout, or undefined when it isn't placed. */
export function findComponent(spec: Spec, id: string): Place | undefined {
  for (const [r, row] of spec.layout.rows.entries()) {
    for (const [c, cell] of row.cells.entries()) {
      const index = cell.components.indexOf(id);
      if (index >= 0) return { row: r, cell: c, index };
    }
  }
  return undefined;
}

/** Columns a row's cells use, offsets included, leaving out one cell if given. */
export function usedColumns(row: Row, except?: number): number {
  return row.cells.reduce((n, cell, i) => (i === except ? n : n + (cell.offset ?? 0) + cell.span), 0);
}

/** Free columns in a row. */
export function freeColumns(spec: Spec, row: number): number {
  const r = spec.layout.rows[row];
  return r ? spec.layout.columns - usedColumns(r) : 0;
}

/** Drops empty cells and rows, keeping at least one row. */
function tidy(spec: Spec) {
  for (const row of spec.layout.rows) row.cells = row.cells.filter((c) => c.components.length > 0);
  spec.layout.rows = spec.layout.rows.filter((r) => r.cells.length > 0);
}

// ── Rows ────────────────────────────────────────────────────────────────────

export function moveRow(spec: Spec, row: number, by: -1 | 1) {
  const rows = spec.layout.rows;
  const to = row + by;
  if (to < 0 || to >= rows.length) return;
  const [moved] = rows.splice(row, 1);
  if (moved) rows.splice(to, 0, moved);
}

/** Why a row can't be removed, or undefined when it can. */
export function cannotRemoveRow(spec: Spec, row: number, registry: ComponentType[]): string | undefined {
  const r = spec.layout.rows[row];
  if (!r) return 'That row no longer exists.';
  if (spec.layout.rows.length === 1) return 'A design needs at least one row.';
  const required = r.cells
    .flatMap((c) => c.components)
    .map((id) => spec.components[id]?.type)
    .find((type) => registry.find((t) => t.type === type)?.required);
  if (required)
    return `This row holds the ${labelFor(required)}, which every invoice needs. Move it to another row first.`;
  return undefined;
}

/** Removes a row and the components in it. */
export function removeRow(spec: Spec, row: number, registry: ComponentType[]): string | undefined {
  const reason = cannotRemoveRow(spec, row, registry);
  if (reason) return reason;
  const [removed] = spec.layout.rows.splice(row, 1);
  for (const id of removed?.cells.flatMap((c) => c.components) ?? []) delete spec.components[id];
  return undefined;
}

export function setRowGap(spec: Spec, row: number, gap: number) {
  const r = spec.layout.rows[row];
  if (r) r.gap = clamp(gap, 0, 60);
}

// ── Cells ───────────────────────────────────────────────────────────────────

/** Sets a cell's width in grid columns, limited to what the row has free. */
export function setSpan(spec: Spec, row: number, cell: number, span: number) {
  const r = spec.layout.rows[row];
  const c = r?.cells[cell];
  if (!r || !c) return;
  const room = spec.layout.columns - usedColumns(r, cell) - (c.offset ?? 0);
  c.span = clamp(Math.round(span), 1, Math.max(1, room));
}

/** Sets the empty columns before a cell, limited to what the row has free. */
export function setOffset(spec: Spec, row: number, cell: number, offset: number) {
  const r = spec.layout.rows[row];
  const c = r?.cells[cell];
  if (!r || !c) return;
  const room = spec.layout.columns - usedColumns(r, cell) - c.span;
  const next = clamp(Math.round(offset), 0, Math.max(0, Math.min(11, room)));
  if (next === 0) delete c.offset;
  else c.offset = next;
}

/** Swaps a cell with its neighbour in the row. */
export function moveCell(spec: Spec, row: number, cell: number, by: -1 | 1) {
  const cells = spec.layout.rows[row]?.cells;
  if (!cells) return;
  const to = cell + by;
  if (to < 0 || to >= cells.length) return;
  const [moved] = cells.splice(cell, 1);
  if (moved) cells.splice(to, 0, moved);
}

export function setCell(spec: Spec, row: number, cell: number, patch: Partial<Pick<Cell, 'gap' | 'align'>>) {
  const c = spec.layout.rows[row]?.cells[cell];
  if (!c) return;
  if ('gap' in patch) c.gap = patch.gap === undefined ? undefined : clamp(patch.gap, 0, 40);
  if ('align' in patch) {
    if (patch.align === 'bottom') c.align = 'bottom';
    else delete c.align;
  }
}

// ── Components ──────────────────────────────────────────────────────────────

export type Target =
  | { kind: 'cell'; row: number; cell: number; index?: number }
  | { kind: 'newRow'; at: number }
  | { kind: 'newCell'; row: number };

/**
 * Moves a component. Targets refer to rows and cells as they are before the
 * move; cells or rows left empty are removed afterwards.
 */
export function moveComponent(spec: Spec, id: string, target: Target): string | undefined {
  const from = findComponent(spec, id);
  if (!from) return 'That component is not placed in the layout.';
  const rows = spec.layout.rows;
  const source = rows[from.row]?.cells[from.cell];
  if (!source) return 'That component is not placed in the layout.';

  // Insert first (by object, so indices stay meaningful), then take it out.
  const marker = `\u0000moving:${id}`;
  source.components[from.index] = marker;
  if (target.kind === 'cell') {
    const cell = rows[target.row]?.cells[target.cell];
    if (!cell) return restore(source, from.index, id, 'That cell no longer exists.');
    const at = clamp(target.index ?? cell.components.length, 0, cell.components.length);
    cell.components.splice(at, 0, id);
  } else if (target.kind === 'newRow') {
    const at = clamp(target.at, 0, rows.length);
    rows.splice(at, 0, { gap: at === 0 ? undefined : 8, cells: [{ components: [id], span: defaultSpan(spec, id) }] });
  } else {
    const row = rows[target.row];
    if (!row) return restore(source, from.index, id, 'That row no longer exists.');
    // The component's own cell frees up if it leaves it empty.
    const freed = row.cells.includes(source) && source.components.length === 1 ? (source.offset ?? 0) + source.span : 0;
    const free = spec.layout.columns - usedColumns(row) + freed;
    if (free < 1) return restore(source, from.index, id, 'That row is full. Make a cell narrower first.');
    row.cells.push({ components: [id], span: free });
  }
  source.components = source.components.filter((c) => c !== marker);
  tidy(spec);
  return undefined;
}

function restore(cell: Cell, index: number, id: string, reason: string): string {
  cell.components[index] = id;
  return reason;
}

/**
 * Moves a component one step up or down: within its cell's stack, and at the
 * edge of the stack into its own row above or below (or past the next row
 * when it already has a row to itself).
 */
export function nudgeComponent(spec: Spec, id: string, by: -1 | 1): string | undefined {
  const at = findComponent(spec, id);
  if (!at) return 'That component is not placed in the layout.';
  const row = spec.layout.rows[at.row];
  const cell = row?.cells[at.cell];
  if (!row || !cell) return undefined;
  const to = at.index + by;
  if (to >= 0 && to < cell.components.length) {
    cell.components.splice(at.index, 1);
    cell.components.splice(to, 0, id);
    return undefined;
  }
  const alone = row.cells.length === 1 && cell.components.length === 1;
  if (alone) {
    moveRow(spec, at.row, by);
    return undefined;
  }
  return moveComponent(spec, id, { kind: 'newRow', at: by < 0 ? at.row : at.row + 1 });
}

/** A free id for a new component of a type: "notes", "notes2", ... */
export function newComponentId(spec: Spec, type: string): string {
  if (!spec.components[type]) return type;
  let n = 2;
  while (spec.components[`${type}${n}`]) n++;
  return `${type}${n}`;
}

/** Adds a component in a new row (after the given row, else at the end) and returns its id. */
export function addComponent(spec: Spec, type: string, afterRow?: number): string {
  const id = newComponentId(spec, type);
  spec.components[id] = { type };
  const at = afterRow === undefined ? spec.layout.rows.length : afterRow + 1;
  spec.layout.rows.splice(at, 0, { gap: 8, cells: [{ components: [id], span: defaultSpan(spec, id) }] });
  return id;
}

/** Why a component can't be removed, or undefined when it can. */
export function cannotRemoveComponent(spec: Spec, id: string, registry: ComponentType[]): string | undefined {
  const c = spec.components[id];
  if (!c) return 'That component no longer exists.';
  if (registry.find((t) => t.type === c.type)?.required) {
    return `Every invoice needs the ${labelFor(c.type)}, so it can't be removed.`;
  }
  const at = findComponent(spec, id);
  if (at && spec.layout.rows.length === 1 && spec.layout.rows[0]?.cells.flatMap((x) => x.components).length === 1) {
    return 'A design needs at least one component.';
  }
  return undefined;
}

export function removeComponent(spec: Spec, id: string, registry: ComponentType[]): string | undefined {
  const reason = cannotRemoveComponent(spec, id, registry);
  if (reason) return reason;
  for (const row of spec.layout.rows) {
    for (const cell of row.cells) cell.components = cell.components.filter((c) => c !== id);
  }
  delete spec.components[id];
  tidy(spec);
  return undefined;
}

/** Sets or clears (undefined) one style override; an empty style is removed. */
export function setStyle<K extends keyof ComponentStyle>(
  spec: Spec,
  id: string,
  key: K,
  value: ComponentStyle[K] | undefined,
) {
  const c = spec.components[id];
  if (!c) return;
  const style: ComponentStyle = { ...(c.style ?? {}) };
  if (value === undefined || (value as unknown) === '') delete style[key];
  else style[key] = value;
  if (Object.keys(style).length === 0) delete c.style;
  else c.style = style;
}

/** Wide, flowing content gets the full width; everything else half of it. */
function defaultSpan(spec: Spec, id: string): number {
  const type = spec.components[id]?.type;
  const full = type === 'lineItems' || type === 'notes' || type === 'divider' || type === 'spacer';
  return full ? spec.layout.columns : Math.max(1, Math.round(spec.layout.columns / 2));
}

// ── Decorations ─────────────────────────────────────────────────────────────

export type DecorationType = Decoration['type'];

/** Page size in millimetres. */
export function pageMM(size: Spec['page']['size']): { width: number; height: number } {
  return size === 'letter' ? { width: 215.9, height: 279.4 } : { width: 210, height: 297 };
}

/**
 * Adds a background shape in a sensible first place: the top-right corner,
 * faint, so it never starts out hiding content.
 */
export function addDecoration(spec: Spec, type: DecorationType): number {
  const { width } = pageMM(spec.page.size);
  const list = spec.decorations ?? [];
  const dec: Decoration =
    type === 'line'
      ? { type, x: spec.page.margins.left, y: spec.page.margins.top / 2, w: 40, stroke: 'accent', thickness: 1.5 }
      : { type, x: width - 60, y: -20, w: 80, h: 80, fill: 'accent', opacity: 0.08 };
  list.push(dec);
  spec.decorations = list;
  return list.length - 1;
}

export function updateDecoration(spec: Spec, index: number, patch: Partial<Decoration>) {
  const d = spec.decorations?.[index];
  if (!d) return;
  for (const [k, v] of Object.entries(patch) as [keyof Decoration, unknown][]) {
    if (v === undefined || v === '') delete d[k];
    else (d as unknown as Record<string, unknown>)[k] = v;
  }
}

export function removeDecoration(spec: Spec, index: number) {
  if (!spec.decorations) return;
  spec.decorations.splice(index, 1);
  if (spec.decorations.length === 0) delete spec.decorations;
}

/** Later shapes draw on top of earlier ones. */
export function moveDecoration(spec: Spec, index: number, by: -1 | 1) {
  const list = spec.decorations;
  if (!list) return;
  const to = index + by;
  if (to < 0 || to >= list.length) return;
  const [moved] = list.splice(index, 1);
  if (moved) list.splice(to, 0, moved);
}

// ── Helpers ─────────────────────────────────────────────────────────────────

function clamp(n: number, lo: number, hi: number): number {
  return Math.min(hi, Math.max(lo, Number.isFinite(n) ? n : lo));
}

const labels: Record<string, string> = {
  lineItems: 'line items',
  totals: 'totals',
};

function labelFor(type: string): string {
  return labels[type] ?? type;
}
