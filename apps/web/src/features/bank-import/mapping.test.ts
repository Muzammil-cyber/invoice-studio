import { describe, expect, it } from 'vitest';
import { mappingProblems, setColumn } from './mapping';

describe('statement mapping', () => {
  it('keeps amount and debit/credit exclusive', () => {
    let m = setColumn({ date: 0, description: 1, debit: 2, credit: 3 }, 'amount', 4);
    expect(m).toMatchObject({ amount: 4, debit: undefined, credit: undefined });
    m = setColumn(m, 'credit', 3);
    expect(m.amount).toBeUndefined();
    expect(m.credit).toBe(3);
  });
  it('explains what is missing', () => {
    expect(mappingProblems({})).toHaveLength(3);
    expect(mappingProblems({ date: 0, description: 1, credit: 2 })).toEqual([]);
    expect(mappingProblems({ date: 0, amount: 2 })).toEqual(['Choose the description column.']);
  });
});
