import { invoicePDF } from '@invoice-studio/api-client';

/** Downloads an invoice's PDF under the server's file name (e.g. INV-2027-001.pdf). */
export async function downloadInvoicePDF(id: string, fallbackName: string) {
  const res = await invoicePDF(id, { download: true });
  const disposition = res.headers.get('content-disposition') ?? '';
  const name = /filename="([^"]+)"/.exec(disposition)?.[1] ?? fallbackName;
  const a = document.createElement('a');
  a.href = URL.createObjectURL(res.data as Blob);
  a.download = name;
  a.click();
  setTimeout(() => URL.revokeObjectURL(a.href), 5_000);
}
