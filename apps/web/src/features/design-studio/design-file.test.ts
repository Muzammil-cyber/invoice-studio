import type { Spec } from '@invoice-studio/api-client';
import { describe, expect, it } from 'vitest';
import { designFileName, designFileText, readDesignFile, suggestedName } from './design-file';

describe('design files', () => {
  it('names the file after the design', () => {
    expect(designFileName('My Grid')).toBe('my-grid.invoice-design.json');
    expect(designFileName('Café Ledger — 2027')).toBe('cafe-ledger-2027.invoice-design.json');
    expect(designFileName('***')).toBe('design.invoice-design.json');
  });

  it('writes the spec version first', () => {
    const text = designFileText({ name: 'A', specVersion: 1 } as Spec);
    expect(text.startsWith('{\n  "specVersion": 1,\n  "name": "A"')).toBe(true);
  });

  it("suggests the design's own name, else the file name", () => {
    expect(suggestedName('{"specVersion":1,"name":" Client A "}', 'x.json')).toBe('Client A');
    expect(suggestedName('{"specVersion":1}', 'studio_grid.invoice-design.json')).toBe('studio grid');
    expect(suggestedName('not json', 'old-design.json')).toBe('old design');
    expect(suggestedName('{}', '.json')).toBe('Imported design');
  });

  it('refuses files over 256 KB before reading them', async () => {
    const big = new File(['x'.repeat(256 * 1024 + 1)], 'big.json');
    expect(await readDesignFile(big)).toEqual({ error: expect.stringMatching(/at most 256 KB/) });
    const ok = new File(['{"specVersion":1,"name":"Small"}'], 'small.json');
    expect(await readDesignFile(ok)).toEqual({ content: '{"specVersion":1,"name":"Small"}', name: 'Small' });
  });
});
