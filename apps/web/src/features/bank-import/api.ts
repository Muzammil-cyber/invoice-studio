import {
  apiFetch,
  type BankImportMapping,
  type BankImportPreview,
  type BankImportResult,
  getCommitBankImportUrl,
  getPreviewBankImportUrl,
} from '@invoice-studio/api-client';

// The generated client sends the mapping as a file part; these send it as a plain
// form value, which is what the API documents.

function form(file: File, mapping?: BankImportMapping, saveMapping = true): FormData {
  const fd = new FormData();
  fd.append('file', file);
  if (mapping) fd.append('mapping', JSON.stringify(mapping));
  if (!saveMapping) fd.append('saveMapping', 'false');
  return fd;
}

/** Dry run: reads the statement and checks every row. Without a mapping the server uses the saved or suggested one. */
export async function previewStatement(
  accountId: string,
  file: File,
  mapping?: BankImportMapping,
  signal?: AbortSignal,
): Promise<BankImportPreview> {
  const res = await apiFetch<{ data: BankImportPreview }>(getPreviewBankImportUrl(accountId), {
    method: 'POST',
    body: form(file, mapping),
    signal,
  });
  return res.data;
}

/** Imports every row that is not a duplicate or invalid, in one go. */
export async function commitStatement(
  accountId: string,
  file: File,
  mapping: BankImportMapping,
  saveMapping: boolean,
): Promise<BankImportResult> {
  const res = await apiFetch<{ data: BankImportResult }>(getCommitBankImportUrl(accountId), {
    method: 'POST',
    body: form(file, mapping, saveMapping),
  });
  return res.data;
}
