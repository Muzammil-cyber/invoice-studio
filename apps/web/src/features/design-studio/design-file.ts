import type { Spec } from '@invoice-studio/api-client';

/** Largest design file the server accepts (256 KB). */
export const MAX_DESIGN_FILE_BYTES = 256 * 1024;

/** A file name for a design: "My Grid" becomes "my-grid.invoice-design.json". */
export function designFileName(name: string): string {
  const slug = name
    .normalize('NFKD')
    .replace(/[\u0300-\u036f]/g, '')
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '')
    .slice(0, 60);
  return `${slug || 'design'}.invoice-design.json`;
}

/** The exported file's text: the spec as JSON, specVersion first. */
export function designFileText(spec: Spec): string {
  const { specVersion, ...rest } = spec;
  return `${JSON.stringify({ specVersion, ...rest }, null, 2)}\n`;
}

/** Downloads the design as a JSON file named after it. */
export function downloadDesign(spec: Spec) {
  const blob = new Blob([designFileText(spec)], { type: 'application/json' });
  const a = document.createElement('a');
  a.href = URL.createObjectURL(blob);
  a.download = designFileName(spec.name);
  a.click();
  setTimeout(() => URL.revokeObjectURL(a.href), 5_000);
}

export type DesignFile = { content: string; name: string } | { error: string };

/**
 * Reads a picked file for import. The browser only checks size and finds a
 * name to suggest; the server does the real validation.
 */
export async function readDesignFile(file: File): Promise<DesignFile> {
  if (file.size > MAX_DESIGN_FILE_BYTES) {
    return {
      error: `${file.name} is ${Math.ceil(file.size / 1024)} KB; design files can be at most 256 KB. Pick a design file exported from Invoice Studio.`,
    };
  }
  const content = await file.text();
  return { content, name: suggestedName(content, file.name) };
}

/** The design's own name if the file has one, else the file name without extensions. */
export function suggestedName(content: string, fileName: string): string {
  try {
    const parsed: unknown = JSON.parse(content);
    if (parsed && typeof parsed === 'object' && 'name' in parsed) {
      const name = (parsed as { name: unknown }).name;
      if (typeof name === 'string' && name.trim()) return name.trim().slice(0, 80);
    }
  } catch {
    // Not JSON: the server explains what's wrong when the import is tried.
  }
  return (
    fileName
      .replace(/(\.invoice-design)?\.json$/i, '')
      .replace(/[-_]+/g, ' ')
      .trim()
      .slice(0, 80) || 'Imported design'
  );
}
