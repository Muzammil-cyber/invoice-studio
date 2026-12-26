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
import { createFileRoute, Link, useNavigate } from '@tanstack/react-router';
import { Download, LoaderCircle, Minus, Plus, RotateCcw } from 'lucide-react';
import { useCallback, useEffect, useState } from 'react';
import { z } from 'zod';
import { Button, buttonVariants, Segmented } from '@/components/ui/controls';
import { BusinessPicker } from '@/features/design-studio/business-picker';
import { Canvas, useFitZoom } from '@/features/design-studio/canvas';
import { Inspector } from '@/features/design-studio/inspector';
import { usePreview } from '@/features/design-studio/preview';
import { lastTemplate, rememberTemplate, SaveDesign, UnsavedChangesGuard } from '@/features/design-studio/save-design';
import { StylePanel, type Update } from '@/features/design-studio/style-panel';
import { errorMessage, unwrap } from '@/lib/api';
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
  const { ref: deskRef, fit } = useFitZoom(preview.data?.pageSize.width);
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
      <header className="col-span-3 flex items-center gap-3 border-b border-line bg-chrome px-4">
        <h1 className="text-[14px] font-semibold">{spec.name}</h1>
        {current && !current.builtin && (
          <span className="text-[12px] text-ink-muted" title={`Saved ${current.version} times`}>
            Your design
          </span>
        )}
        {changed && (
          <>
            <span className="text-[12px] text-ink-muted">Unsaved changes</span>
            <Button variant="ghost" size="sm" onClick={() => original && setSpec(structuredClone(original))}>
              <RotateCcw className="size-3.5" /> Reset
            </Button>
          </>
        )}
        <div className="flex-1" />
        {profiles && profiles.length > 1 && (
          <BusinessPicker
            profiles={profiles}
            value={businessId ?? preview.data?.business?.id ?? profiles[0]?.id ?? ''}
            onChange={setBusinessPref}
          />
        )}
        {profiles && profiles.length === 0 && (
          <Link
            to="/settings/business/new"
            className={buttonVariants({ variant: 'ghost', size: 'sm' })}
            title="The preview uses a sample business until you add yours"
          >
            Add your business
          </Link>
        )}
        <Segmented
          label="Sample invoice"
          value={sample}
          options={[
            { value: 'short', label: '1 line' },
            { value: 'long', label: '30 lines' },
          ]}
          onChange={setSample}
        />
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
            className="w-12 text-center text-[12px] tabular-nums text-ink-muted hover:text-ink"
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
        <Button variant="primary" onClick={downloadPDF} disabled={downloading || problems.length > 0}>
          {downloading ? <LoaderCircle className="size-3.5 animate-spin" /> : <Download className="size-3.5" />}
          Download PDF
        </Button>
        {current && (
          <SaveDesign
            spec={spec}
            template={current}
            changed={changed}
            onOpen={(id) => navigate({ search: { template: id }, ignoreBlocker: true })}
          />
        )}
        <UnsavedChangesGuard changed={changed} />
      </header>

      <aside className="min-h-0 overflow-hidden border-r border-line bg-chrome">
        <StylePanel
          spec={spec}
          update={update}
          templates={list ?? []}
          templateId={template}
          onTemplate={(id) => navigate({ search: { template: id } })}
          fonts={reg.fonts}
          editingDark={variant === 'dark'}
        />
      </aside>

      <div ref={deskRef} className="relative min-h-0 overflow-auto bg-desk">
        {preview.isFetching && (
          <div className="absolute top-3 right-3 z-10 flex items-center gap-1.5 rounded-full bg-panel px-2.5 py-1 text-[12px] text-ink-muted shadow">
            <LoaderCircle className="size-3 animate-spin" /> Rendering
          </div>
        )}
        {preview.data ? (
          <Canvas preview={preview.data} spec={spec} zoom={zoom} selected={selected} onSelect={setSelected} />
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
        />
      </aside>
    </div>
  );
}
