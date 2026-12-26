import { type BusinessProfile, deleteBusinessLogo, uploadBusinessLogo } from '@invoice-studio/api-client';
import { ImageUp, LoaderCircle, Trash2 } from 'lucide-react';
import { useRef, useState } from 'react';
import { Button } from '@/components/ui/controls';
import { errorMessage, unwrap } from '@/lib/api';

export const MAX_LOGO_BYTES = 5 * 1024 * 1024;

/** A quick check before uploading; the server checks the image itself. */
export function checkLogoFile(file: { type: string; size: number; name: string }): string | null {
  if (/\.svg$/i.test(file.name) || file.type === 'image/svg+xml') {
    return 'SVG logos aren’t supported because they can contain scripts. Export your logo as PNG or JPEG.';
  }
  if (file.type !== 'image/png' && file.type !== 'image/jpeg') {
    return 'Choose a PNG or JPEG image.';
  }
  if (file.size > MAX_LOGO_BYTES) return 'The logo is larger than 5 MB. Export a smaller image and try again.';
  return null;
}

/** Shows the profile's logo with upload and remove actions. */
export function LogoField({
  profile,
  onSaved,
}: {
  profile: BusinessProfile | undefined;
  onSaved: (p: BusinessProfile) => void;
}) {
  const input = useRef<HTMLInputElement>(null);
  const [busy, setBusy] = useState<'upload' | 'remove' | null>(null);
  const [error, setError] = useState<string | null>(null);

  if (!profile) {
    return <p className="text-[13px] text-ink-muted">Save the profile first, then add its logo here.</p>;
  }
  const id = profile.id;

  async function upload(file: File) {
    const problem = checkLogoFile(file);
    if (problem) {
      setError(problem);
      return;
    }
    setBusy('upload');
    setError(null);
    try {
      onSaved(unwrap(await uploadBusinessLogo(id, { file })));
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(null);
      if (input.current) input.current.value = '';
    }
  }

  async function remove() {
    setBusy('remove');
    setError(null);
    try {
      onSaved(unwrap(await deleteBusinessLogo(id)));
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(null);
    }
  }

  return (
    <div className="grid gap-3">
      <div className="flex items-center gap-4">
        <div
          className="grid h-24 w-44 shrink-0 place-items-center overflow-hidden rounded-md border border-line bg-panel p-3"
          style={{
            // A faint checkerboard shows which parts of the logo are transparent.
            backgroundImage:
              'linear-gradient(45deg, var(--line) 25%, transparent 25%, transparent 75%, var(--line) 75%), linear-gradient(45deg, var(--line) 25%, transparent 25%, transparent 75%, var(--line) 75%)',
            backgroundSize: '12px 12px',
            backgroundPosition: '0 0, 6px 6px',
          }}
        >
          {profile.logoUrl ? (
            <img src={profile.logoUrl} alt={`${profile.name} logo`} className="max-h-full max-w-full object-contain" />
          ) : (
            <span className="rounded bg-panel px-1.5 text-[12px] text-ink-muted">No logo</span>
          )}
        </div>
        <div className="grid gap-2">
          <div className="flex flex-wrap gap-2">
            <Button size="sm" onClick={() => input.current?.click()} disabled={busy !== null}>
              {busy === 'upload' ? (
                <LoaderCircle className="size-3.5 animate-spin" />
              ) : (
                <ImageUp className="size-3.5" />
              )}
              {profile.logoUrl ? 'Replace logo' : 'Upload logo'}
            </Button>
            {profile.logoUrl && (
              <Button size="sm" variant="ghost" onClick={remove} disabled={busy !== null}>
                {busy === 'remove' ? (
                  <LoaderCircle className="size-3.5 animate-spin" />
                ) : (
                  <Trash2 className="size-3.5" />
                )}
                Remove
              </Button>
            )}
          </div>
          <p className="text-[12px] text-ink-muted">PNG or JPEG, up to 5 MB and 4000 px wide.</p>
        </div>
      </div>
      <input
        ref={input}
        type="file"
        accept="image/png,image/jpeg"
        className="sr-only"
        aria-label="Logo file"
        tabIndex={-1}
        onChange={(e) => {
          const f = e.target.files?.[0];
          if (f) void upload(f);
        }}
      />
      {error && (
        <p role="alert" className="text-[12px] text-danger">
          {error}
        </p>
      )}
    </div>
  );
}
