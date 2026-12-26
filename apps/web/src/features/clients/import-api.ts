import {
  apiFetch,
  type ClientImportCommitOutputBody,
  type ClientImportMapping,
  type ClientImportPreviewOutputBody,
  getCommitClientImportUrl,
  getPreviewClientImportUrl,
} from '@invoice-studio/api-client';

// The generated client sends the mapping as a file part; these send it as a plain
// form value, which is what the API documents.

function form(file: File, mapping?: ClientImportMapping): FormData {
  const fd = new FormData();
  fd.append('file', file);
  if (mapping) fd.append('mapping', JSON.stringify(mapping));
  return fd;
}

/** Dry run: reads the file and checks every row. Without a mapping the server suggests one. */
export async function previewImport(
  file: File,
  mapping?: ClientImportMapping,
  signal?: AbortSignal,
): Promise<ClientImportPreviewOutputBody> {
  const res = await apiFetch<{ data: ClientImportPreviewOutputBody }>(getPreviewClientImportUrl(), {
    method: 'POST',
    body: form(file, mapping),
    signal,
  });
  return res.data;
}

/** Imports every valid row in one go and reports the rows that were skipped. */
export async function commitImport(file: File, mapping: ClientImportMapping): Promise<ClientImportCommitOutputBody> {
  const res = await apiFetch<{ data: ClientImportCommitOutputBody }>(getCommitClientImportUrl(), {
    method: 'POST',
    body: form(file, mapping),
  });
  return res.data;
}
