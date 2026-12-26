import { FileDown } from 'lucide-react';
import { buttonVariants } from '@/components/ui/controls';
import { csvHref } from './format';

/**
 * "Export CSV" for a list page. The download uses the same filters as the list
 * (pass them as they are; empty values and "all" are left out), and every
 * matching row, not just the loaded page.
 */
export function CsvLink({
  path,
  filters = {},
  label = 'Export CSV',
}: {
  /** The list's CSV endpoint, e.g. getExportInvoicesCsvUrl(). */
  path: string;
  filters?: Record<string, string | number | boolean | null | undefined>;
  label?: string;
}) {
  return (
    <a href={csvHref(path, filters)} download className={buttonVariants({})} data-testid="csv-export">
      <FileDown className="size-3.5" aria-hidden /> {label}
    </a>
  );
}
