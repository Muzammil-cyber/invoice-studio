import {
  ApiError,
  designPDF,
  type RenderRequestSample,
  type RenderRequestVariant,
  type Spec,
  useGetDesignRegistry,
  useGetTemplate,
  useListBusinessProfiles,
  useListTemplates,
} from '@invoice-studio/api-client';
import { createFileRoute, useNavigate } from '@tanstack/react-router';
import {
  Copy,
  Download,
  Ellipsis,
  FileDown,
  FileUp,
  History,
  LoaderCircle,
  Minus,
  Plus,
  RotateCcw,
  SlidersHorizontal,
  Trash2,
} from 'lucide-react';
import { useCallback, useEffect, useRef, useState } from 'react';
import { z } from 'zod';
import { Button, Segmented } from '@/components/ui/controls';
import { MenuItem, MenuSeparator, Popover } from '@/components/ui/popover';
import { DesignAssistant } from '@/features/ai/design-assistant';
import { BusinessPicker } from '@/features/design-studio/business-picker';
import { Canvas, useFitZoom } from '@/features/design-studio/canvas';
import { DecorationsPanel } from '@/features/design-studio/decorations-panel';
import { downloadDesign } from '@/features/design-studio/design-file';
import { ImportDesign } from '@/features/design-studio/import-design';
import { Inspector } from '@/features/design-studio/inspector';
import { LayoutPanel } from '@/features/design-studio/layout-panel';
import { usePreview } from '@/features/design-studio/preview';
import { lastTemplate, rememberTemplate, SaveDesign, UnsavedChangesGuard } from '@/features/design-studio/save-design';
import { StylePanel, type Update } from '@/features/design-studio/style-panel';
import { VersionHistory } from '@/features/design-studio/version-history';
import { errorMessage, unwrap } from '@/lib/api';
import { cn } from '@/lib/cn';
import { useTheme } from '@/lib/theme';

export const Route = createFileRoute('/design')({
  validateSearch: z.object({ template: z.string().optional() }),
  component: DesignStudio,
});

function DesignStudio() {
  const search = Route.useSearch();
  const navigate = useNavigate({ from: Route.fullPath });
  const { isDark } = useTheme();

  const templates = useListTemplates();
  const list = templates.data ? unwrap(templates.data) : undefined;
  // Without ?template=, reopen the design used last (if it still exists).
  const remembered = lastTemplate();
  const template =
    search.template ?? (remembered && (!list || list.some((t) => t.id === remembered)) ? remembered : 'grid');
  useEffect(() => rememberTemplate(template), [template]);
  const current = list?.find((t) => t.id === template);
  const registry = useGetDesignRegistry();
  const loaded = useGetTemplate(template);
  const businesses = useListBusinessProfiles();
  const profiles = businesses.data ? unwrap(businesses.data) : undefined;

  const [spec, setSpec] = useState<Spec>();
  const [selected, setSelected] = useState<string | null>(null);
  const [sample, setSample] = useState<RenderRequestSample>('short');
  const [variantPref, setVariantPref] = useState<RenderRequestVariant | null>(null);
  const [zoomPref, setZoomPref] = useState<number | null>(null);
  const [downloading, setDownloading] = useState(false);
  // The dialog on screen. Import, History and the save dialogs are opened from the "More actions" menu.
  const [dialog, setDialog] = useState<'import' | 'history' | 'copy' | 'delete' | null>(null);
  const saveDialog = dialog === 'copy' || dialog === 'delete' ? dialog : null;
  const [panel, setPanel] = useState<'style' | 'layout' | 'shapes'>('style');
  // Which business the preview shows; unset means the default profile.
  const [businessPref, setBusinessPref] = useState<string | null>(null);
  const businessId = businessPref && profiles?.some((p) => p.id === businessPref) ? businessPref : undefined;

  // Load the template's spec whenever the chosen template changes.
  const original = loaded.data ? unwrap(loaded.data) : undefined;
  useEffect(() => {
    if (original) {
      setSpec(structuredClone(original));
      setSelected(null);
    }
  }, [original]);

  const update: Update = useCallback((fn) => {
    setSpec((s) => {
      if (!s) return s;
      const next = structuredClone(s);
      fn(next);
      return next;
    });
  }, []);

  // A design without a dark variant looks the same in both app themes.
  const hasDark = Boolean(spec?.variants?.dark);
  const variant: RenderRequestVariant = hasDark ? (variantPref ?? (isDark ? 'dark' : 'default')) : 'default';

  const preview = usePreview(spec, sample, variant, businessId);
  // While the design has a problem the renderer can't draw, keep the last good
  // page on screen (faded) rather than an empty desk.
  const lastGood = useRef(preview.data);
  if (preview.data) lastGood.current = preview.data;
  const shown = preview.data ?? lastGood.current;
  const stale = !preview.data && !!shown;
  const { ref: deskRef, fit } = useFitZoom(shown?.pageSize.width);
  const zoom = zoomPref ?? fit;

  const problems =
    preview.error instanceof ApiError && preview.error.status === 422 ? (preview.error.problem?.errors ?? []) : [];

  async function downloadPDF() {
    if (!spec) return;
    setDownloading(true);
    try {
      const res = await designPDF({ spec, sample, variant, businessProfileId: businessId });
      const blob = res.data as unknown as Blob;
      const a = document.createElement('a');
      a.href = URL.createObjectURL(blob);
      a.download = `${spec.name.toLowerCase().replace(/\s+/g, '-')}-preview.pdf`;
      a.click();
      setTimeout(() => URL.revokeObjectURL(a.href), 5_000);
    } catch (err) {
      alert(errorMessage(err));
    } finally {
      setDownloading(false);
    }
  }

  if (!spec || !templates.data || !registry.data) {
    return (
      <div className="grid h-full place-items-center text-ink-muted">
        {loaded.isError ? errorMessage(loaded.error) : <LoaderCircle className="size-5 animate-spin" />}
      </div>
    );
  }
  const reg = unwrap(registry.data);
  const changed = JSON.stringify(spec) !== JSON.stringify(original);

  return (
    <div className="grid h-full min-h-0 grid-cols-[272px_minmax(0,1fr)_288px] grid-rows-[48px_minmax(0,1fr)] overflow-hidden">
      <header className="col-span-3 flex min-w-0 items-center gap-3 border-b border-line bg-chrome px-4">
        <div className="flex min-w-0 flex-1 items-center gap-3">
          <h1 className="truncate text-[14px] font-semibold">{spec.name}</h1>
          {current && !current.builtin && (
            <span className="shrink-0 text-[12px] text-ink-muted" title={`Saved ${current.version} times`}>
              Your design
            </span>
          )}
          {changed && (
            <>
              <span className="shrink-0 text-[12px] text-ink-muted">Unsaved changes</span>
              <Button
                variant="ghost"
                size="sm"
                className="shrink-0"
                onClick={() => original && setSpec(structuredClone(original))}
              >
                <RotateCcw className="size-3.5" /> Reset
              </Button>
            </>
          )}
        </div>
        <div className="flex shrink-0 items-center gap-2">
          {profiles && profiles.length > 1 && (
            <BusinessPicker
              profiles={profiles}
              value={businessId ?? preview.data?.business?.id ?? profiles[0]?.id ?? ''}
              onChange={setBusinessPref}
            />
          )}
          <DesignAssistant
            spec={spec}
            onUse={(next) => {
              setSpec(structuredClone(next));
              setSelected(null);
            }}
          />
          <div className="flex items-center gap-0.5">
            <Button
              variant="ghost"
              size="icon"
              aria-label="Zoom out"
              onClick={() => setZoomPref(Math.max(0.3, zoom - 0.1))}
            >
              <Minus className="size-3.5" />
            </Button>
            <button
              type="button"
              className="w-11 text-center text-[12px] tabular-nums text-ink-muted hover:text-ink"
              onClick={() => setZoomPref(null)}
              title="Fit to width"
            >
              {Math.round(zoom * 100)}%
            </button>
            <Button
              variant="ghost"
              size="icon"
              aria-label="Zoom in"
              onClick={() => setZoomPref(Math.min(2.5, zoom + 0.1))}
            >
              <Plus className="size-3.5" />
            </Button>
          </div>
          <Popover
            label="View options"
            kind="panel"
            trigger={
              <>
                <SlidersHorizontal className="size-3.5" /> View
              </>
            }
            className="grid w-64 gap-3 p-3"
          >
            <div className="grid justify-items-start gap-1.5">
              <span className="text-[12px] text-ink-muted">Sample invoice</span>
              <Segmented
                label="Sample invoice"
                value={sample}
                options={[
                  { value: 'short', label: '1 line' },
                  { value: 'long', label: '30 lines' },
                ]}
                onChange={setSample}
              />
            </div>
            <div className="grid justify-items-start gap-1.5">
              <span className="text-[12px] text-ink-muted">Design variant</span>
              <Segmented
                label="Design variant"
                value={variant}
                options={[
                  { value: 'default', label: 'Light' },
                  {
                    value: 'dark',
                    label: 'Dark',
                    disabled: !hasDark,
                    title: hasDark ? undefined : 'This design has one look for both themes',
                  },
                ]}
                onChange={setVariantPref}
              />
            </div>
          </Popover>
          <Popover label="More actions" kind="menu" trigger={<Ellipsis className="size-4" />} className="w-52">
            {(close) => (
              <>
                <MenuItem
                  icon={<FileUp className="size-3.5" />}
                  onClick={() => {
                    close();
                    setDialog('import');
                  }}
                >
                  Import
                </MenuItem>
                <MenuItem
                  icon={<FileDown className="size-3.5" />}
                  onClick={() => {
                    close();
                    downloadDesign(spec);
                  }}
                  title="Download this design, with any unsaved changes, as a file you can import later"
                >
                  Export
                </MenuItem>
                {current && !current.builtin && (
                  <>
                    <MenuItem
                      icon={<History className="size-3.5" />}
                      onClick={() => {
                        close();
                        setDialog('history');
                      }}
                      title="See and restore earlier versions"
                    >
                      History
                    </MenuItem>
                    <MenuItem
                      icon={<Copy className="size-3.5" />}
                      onClick={() => {
                        close();
                        setDialog('copy');
                      }}
                    >
                      Save a copy
                    </MenuItem>
                    <MenuSeparator />
                    <MenuItem
                      danger
                      icon={<Trash2 className="size-3.5" />}
                      onClick={() => {
                        close();
                        setDialog('delete');
                      }}
                    >
                      Delete design
                    </MenuItem>
                  </>
                )}
              </>
            )}
          </Popover>
          <Button variant="secondary" onClick={downloadPDF} disabled={downloading || problems.length > 0}>
            {downloading ? <LoaderCircle className="size-3.5 animate-spin" /> : <Download className="size-3.5" />}
            Download PDF
          </Button>
          {current && (
            <SaveDesign
              spec={spec}
              template={current}
              changed={changed}
              onOpen={(id) => navigate({ search: { template: id }, ignoreBlocker: true })}
              dialog={saveDialog}
              onDialog={(d) => setDialog(d)}
            />
          )}
        </div>
        <ImportDesign
          open={dialog === 'import'}
          onClose={() => setDialog(null)}
          onImported={(id) => {
            setDialog(null);
            navigate({ search: { template: id } });
          }}
        />
        {current && !current.builtin && (
          <VersionHistory
            template={current}
            changed={changed}
            businessId={businessId}
            open={dialog === 'history'}
            onClose={() => setDialog(null)}
          />
        )}
        <UnsavedChangesGuard changed={changed} />
      </header>

      <aside className="min-h-0 overflow-hidden border-r border-line bg-chrome">
        <div className="h-full overflow-y-auto">
          <div className="sticky top-0 z-10 border-b border-line bg-chrome px-4 py-2.5">
            <Segmented
              label="Editing"
              value={panel}
              options={[
                { value: 'style', label: 'Style' },
                { value: 'layout', label: 'Layout' },
                { value: 'shapes', label: 'Shapes' },
              ]}
              onChange={setPanel}
            />
          </div>
          {panel === 'style' && (
            <StylePanel
              spec={spec}
              update={update}
              templates={list ?? []}
              templateId={template}
              onTemplate={(id) => navigate({ search: { template: id } })}
              fonts={reg.fonts}
              editingDark={variant === 'dark'}
            />
          )}
          {panel === 'layout' && (
            <LayoutPanel
              spec={spec}
              update={update}
              registry={reg.components}
              selected={selected}
              onSelect={setSelected}
            />
          )}
          {panel === 'shapes' && <DecorationsPanel spec={spec} update={update} issues={preview.data?.issues ?? []} />}
        </div>
      </aside>

      <div ref={deskRef} className="relative min-h-0 overflow-auto bg-desk">
        {preview.isFetching && (
          <div className="absolute top-3 right-3 z-10 flex items-center gap-1.5 rounded-full bg-panel px-2.5 py-1 text-[12px] text-ink-muted shadow">
            <LoaderCircle className="size-3 animate-spin" /> Rendering
          </div>
        )}
        {stale && (
          <div
            role="status"
            className="sticky top-3 z-10 mx-auto mt-3 w-fit max-w-[90%] rounded-md border border-line bg-panel px-3 py-1.5 text-[13px] text-ink shadow"
          >
            {problems.length > 0
              ? 'Preview paused: fix the problem under Checks to see your latest changes.'
              : `Preview paused: ${errorMessage(preview.error)}`}
          </div>
        )}
        {shown ? (
          <div className={cn(stale && 'opacity-50 transition-opacity')}>
            <Canvas preview={shown} spec={spec} zoom={zoom} selected={selected} onSelect={setSelected} />
          </div>
        ) : preview.isError && problems.length === 0 ? (
          <div className="grid h-full place-items-center text-ink-muted">{errorMessage(preview.error)}</div>
        ) : null}
      </div>

      <aside className="min-h-0 overflow-hidden border-l border-line bg-chrome">
        <Inspector
          spec={spec}
          update={update}
          selected={selected}
          registry={reg.components}
          issues={preview.data?.issues ?? []}
          problems={problems}
          onSelect={setSelected}
        />
      </aside>
    </div>
  );
}
