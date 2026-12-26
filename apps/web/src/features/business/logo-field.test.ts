import { describe, expect, it } from 'vitest';
import { checkLogoFile, MAX_LOGO_BYTES } from './logo-field';

describe('checkLogoFile', () => {
  it('accepts PNG and JPEG up to 5 MB', () => {
    expect(checkLogoFile({ name: 'a.png', type: 'image/png', size: 1000 })).toBeNull();
    expect(checkLogoFile({ name: 'a.jpg', type: 'image/jpeg', size: MAX_LOGO_BYTES })).toBeNull();
  });

  it('explains why other files are refused', () => {
    expect(checkLogoFile({ name: 'a.svg', type: 'image/svg+xml', size: 10 })).toMatch(/SVG/);
    expect(checkLogoFile({ name: 'a.svg', type: '', size: 10 })).toMatch(/SVG/);
    expect(checkLogoFile({ name: 'a.gif', type: 'image/gif', size: 10 })).toMatch(/PNG or JPEG/);
    expect(checkLogoFile({ name: 'a.png', type: 'image/png', size: MAX_LOGO_BYTES + 1 })).toMatch(/5 MB/);
  });
});
