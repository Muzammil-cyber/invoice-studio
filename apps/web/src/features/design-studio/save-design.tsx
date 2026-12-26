import {
  createTemplate,
  deleteTemplate,
  getGetTemplateQueryKey,
  getListTemplatesQueryKey,
  type Spec,
  saveTemplate,
  type TemplateSummary,
} from '@invoice-studio/api-client';
import { useQueryClient } from '@tanstack/react-query';
import { useBlocker } from '@tanstack/react-router';
import { LoaderCircle, Save, Trash2 } from 'lucide-react';
import { type FormEvent, useState } from 'react';
import { Button } from '@/components/ui/controls';
import { FormError, FormField, TextInput } from '@/components/ui/form';
import { Dialog } from '@/components/ui/page';
import { errorMessage, unwrap } from '@/lib/api';

const LAST_TEMPLATE_KEY = 'design-studio.template';

/** The template Design Studio opened last, so coming back shows the same one. */
export function lastTemplate(): string | undefined {
  try {
    return localStorage.getItem(LAST_TEMPLATE_KEY) ?? undefined;
  } catch {
    return undefined;
  }
}

export function rememberTemplate(id: string) {
  try {
    localStorage.setItem(LAST_TEMPLATE_KEY, id);
  } catch {
    // Private mode or storage full: only the convenience is lost.
  }
}

type Props = {
  spec: Spec;
  template: TemplateSummary;
  changed: boolean;
  /** Called with the template now open, after saving a copy or deleting. */
  onOpen: (id: string) => void;
};

/**
 * Save controls. Built-in templates can't change, so edits to one are saved as
 * a new design; your own designs save a new version in place.
 */
export function SaveDesign({ spec, template, changed, onOpen }: Props) {
  const qc = useQueryClient();
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string>();
  const [naming, setNaming] = useState(false);
  const [confirmDelete, setConfirmDelete] = useState(false);

  async function refresh(id: string) {
    await Promise.all([
      qc.invalidateQueries({ queryKey: getListTemplatesQueryKey() }),
      qc.invalidateQueries({ queryKey: getGetTemplateQueryKey(id) }),
    ]);
  }

  async function saveInPlace() {
    setSaving(true);
    setError(undefined);
    try {
      unwrap(await saveTemplate(template.id, { name: template.name, spec }));
      await refresh(template.id);
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setSaving(false);
    }
  }

  async function saveCopy(name: string) {
    const saved = unwrap(await createTemplate({ name, spec }));
    await refresh(saved.id);
    setNaming(false);
    onOpen(saved.id);
  }

  async function remove() {
    await deleteTemplate(template.id);
    await qc.invalidateQueries({ queryKey: getListTemplatesQueryKey() });
    setConfirmDelete(false);
    onOpen(template.basedOn || 'grid');
  }

  return (
    <>
      {error && (
        <span role="alert" className="max-w-56 truncate text-[12px] text-danger" title={error}>
          {error}
        </span>
      )}
      {template.builtin ? (
        <Button variant={changed ? 'primary' : 'secondary'} onClick={() => setNaming(true)}>
          <Save className="size-3.5" /> Save as new design
        </Button>
      ) : (
        <>
          <Button variant="ghost" size="icon" aria-label="Delete this design" onClick={() => setConfirmDelete(true)}>
            <Trash2 className="size-3.5" />
          </Button>
          <Button variant="secondary" onClick={() => setNaming(true)}>
            Save a copy
          </Button>
          <Button variant="primary" onClick={saveInPlace} disabled={!changed || saving}>
            {saving ? <LoaderCircle className="size-3.5 animate-spin" /> : <Save className="size-3.5" />}
            {changed ? 'Save' : 'Saved'}
          </Button>
        </>
      )}
      <NameDialog
        open={naming}
        initial={template.builtin ? `My ${template.name}` : `${template.name} copy`}
        builtinName={template.builtin ? template.name : undefined}
        onClose={() => setNaming(false)}
        onSave={saveCopy}
      />
      <ConfirmDialog
        open={confirmDelete}
        title={`Delete ${template.name}?`}
        confirm="Delete design"
        onClose={() => setConfirmDelete(false)}
        onConfirm={remove}
      >
        It disappears from your design lists. Invoices already issued keep their design, and drafts using it keep it
        until you pick another.
      </ConfirmDialog>
    </>
  );
}

function NameDialog({
  open,
  initial,
  builtinName,
  onClose,
  onSave,
}: {
  open: boolean;
  initial: string;
  builtinName?: string;
  onClose: () => void;
  onSave: (name: string) => Promise<void>;
}) {
  const [name, setName] = useState(initial);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string>();
  const [wasOpen, setWasOpen] = useState(open);
  if (open !== wasOpen) {
    setWasOpen(open);
    if (open) {
      setName(initial);
      setError(undefined);
    }
  }

  async function submit(e: FormEvent) {
    e.preventDefault();
    if (!name.trim()) {
      setError('Give the design a name.');
      return;
    }
    setBusy(true);
    setError(undefined);
    try {
      await onSave(name.trim());
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  }

  return (
    <Dialog open={open} onClose={onClose} title="Save as a new design">
      <form id="save-design" onSubmit={submit} className="grid gap-3">
        {builtinName && (
          <p className="m-0 text-[13px] text-ink-muted">
            {builtinName} is built in and stays as it is. Your changes become a design of your own that you can use on
            invoices and keep editing.
          </p>
        )}
        <FormField label="Name" error={error}>
          <TextInput value={name} onChange={(e) => setName(e.target.value)} maxLength={80} autoFocus />
        </FormField>
      </form>
      <div className="mt-4 flex justify-end gap-2">
        <Button variant="ghost" onClick={onClose}>
          Cancel
        </Button>
        <Button variant="primary" type="submit" form="save-design" disabled={busy}>
          {busy && <LoaderCircle className="size-3.5 animate-spin" />}
          Save design
        </Button>
      </div>
    </Dialog>
  );
}

function ConfirmDialog({
  open,
  title,
  confirm,
  children,
  onClose,
  onConfirm,
}: {
  open: boolean;
  title: string;
  confirm: string;
  children: React.ReactNode;
  onClose: () => void;
  onConfirm: () => Promise<void> | void;
}) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string>();
  async function go() {
    setBusy(true);
    setError(undefined);
    try {
      await onConfirm();
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  }
  return (
    <Dialog open={open} onClose={onClose} title={title}>
      <p className="m-0 text-[13px] text-ink-muted">{children}</p>
      {error && <FormError>{error}</FormError>}
      <div className="mt-4 flex justify-end gap-2">
        <Button variant="ghost" onClick={onClose}>
          Cancel
        </Button>
        <Button variant="danger" onClick={go} disabled={busy}>
          {confirm}
        </Button>
      </div>
    </Dialog>
  );
}

/**
 * Asks before leaving Design Studio, switching template or closing the tab
 * while there are unsaved changes.
 */
export function UnsavedChangesGuard({ changed }: { changed: boolean }) {
  const blocker = useBlocker({ shouldBlockFn: () => changed, enableBeforeUnload: () => changed, withResolver: true });
  return (
    <ConfirmDialog
      open={blocker.status === 'blocked'}
      title="Discard your changes?"
      confirm="Discard changes"
      onClose={() => blocker.reset?.()}
      onConfirm={() => blocker.proceed?.()}
    >
      This design has changes you haven't saved. Save them first if you want to keep them.
    </ConfirmDialog>
  );
}
