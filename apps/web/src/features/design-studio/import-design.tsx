import { ApiError, getListTemplatesQueryKey, importTemplate } from '@invoice-studio/api-client';
import { useQueryClient } from '@tanstack/react-query';
import { LoaderCircle } from 'lucide-react';
import { type FormEvent, useId, useState } from 'react';
import { Button } from '@/components/ui/controls';
import { FormError, FormField, TextInput } from '@/components/ui/form';
import { Dialog } from '@/components/ui/page';
import { errorMessage, unwrap } from '@/lib/api';
import { readDesignFile } from './design-file';

/**
 * The "Import" dialog: imports a design file (made with "Export") as a new saved design. The file
 * is plain data; the server checks it against the design format and the
 * design rules before saving anything.
 */
export function ImportDesign({
  open,
  onClose,
  onImported,
}: {
  open: boolean;
  onClose: () => void;
  onImported: (id: string) => void;
}) {
  return <ImportDialog open={open} onClose={onClose} onImported={onImported} />;
}

function ImportDialog({
  open,
  onClose,
  onImported,
}: {
  open: boolean;
  onClose: () => void;
  onImported: (id: string) => void;
}) {
  const qc = useQueryClient();
  const fileId = useId();
  const [content, setContent] = useState<string>();
  const [fileName, setFileName] = useState<string>();
  const [name, setName] = useState('');
  const [error, setError] = useState<string>();
  const [details, setDetails] = useState<string[]>([]);
  const [busy, setBusy] = useState(false);
  const [wasOpen, setWasOpen] = useState(open);
  if (open !== wasOpen) {
    setWasOpen(open);
    if (open) {
      setContent(undefined);
      setFileName(undefined);
      setName('');
      setError(undefined);
      setDetails([]);
    }
  }

  async function pick(file: File | undefined) {
    setError(undefined);
    setDetails([]);
    setContent(undefined);
    setFileName(file?.name);
    if (!file) return;
    const read = await readDesignFile(file);
    if ('error' in read) {
      setError(read.error);
      return;
    }
    setContent(read.content);
    setName(read.name);
  }

  async function submit(e: FormEvent) {
    e.preventDefault();
    if (!content) {
      setError('Pick a design file to import.');
      return;
    }
    if (!name.trim()) {
      setError('Give the design a name.');
      return;
    }
    setBusy(true);
    setError(undefined);
    setDetails([]);
    try {
      const saved = unwrap(await importTemplate({ name: name.trim(), content }));
      await qc.invalidateQueries({ queryKey: getListTemplatesQueryKey() });
      onImported(saved.id);
    } catch (err) {
      setError(errorMessage(err));
      if (err instanceof ApiError) {
        setDetails((err.problem?.errors ?? []).map((d) => d.message ?? '').filter(Boolean));
      }
    } finally {
      setBusy(false);
    }
  }

  return (
    <Dialog open={open} onClose={onClose} title="Import a design">
      <form id="import-design" onSubmit={submit} className="grid gap-3">
        <p className="m-0 text-[13px] text-ink-muted">
          Pick a design file exported from Invoice Studio. It becomes a new design of your own; nothing you already have
          changes.
        </p>
        <div className="grid gap-1.5">
          <label htmlFor={fileId} className="text-[12px] font-medium text-ink">
            Design file
          </label>
          <input
            id={fileId}
            type="file"
            accept=".json,application/json"
            onChange={(e) => pick(e.target.files?.[0])}
            className="text-[13px] file:mr-3 file:h-8 file:cursor-pointer file:rounded-md file:border file:border-line file:bg-panel file:px-3 file:text-[13px] file:font-medium file:text-ink hover:file:border-line-strong"
          />
          <span className="text-[12px] text-ink-muted">
            {fileName && content ? `${fileName} is ready to import.` : 'A .json file, at most 256 KB.'}
          </span>
        </div>
        <FormField label="Name">
          <TextInput value={name} onChange={(e) => setName(e.target.value)} maxLength={80} disabled={!content} />
        </FormField>
        {error && (
          <FormError>
            {error}
            {details.length > 0 && (
              <ul className="mt-1.5 mb-0 grid max-h-40 list-disc gap-0.5 overflow-y-auto pl-4 text-[12px]">
                {details.map((d) => (
                  <li key={d}>{d}</li>
                ))}
              </ul>
            )}
          </FormError>
        )}
      </form>
      <div className="mt-4 flex justify-end gap-2">
        <Button variant="ghost" onClick={onClose}>
          Cancel
        </Button>
        <Button variant="primary" type="submit" form="import-design" disabled={busy || !content}>
          {busy && <LoaderCircle className="size-3.5 animate-spin" />}
          Import design
        </Button>
      </div>
    </Dialog>
  );
}
