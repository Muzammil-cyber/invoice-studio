import type { BusinessProfile } from '@invoice-studio/api-client';
import { useId } from 'react';
import { Select } from '@/components/ui/controls';

/** Chooses which business profile the preview shows. Only rendered when there is more than one. */
export function BusinessPicker({
  profiles,
  value,
  onChange,
}: {
  profiles: BusinessProfile[];
  value: string;
  onChange: (id: string) => void;
}) {
  const id = useId();
  return (
    <div className="flex items-center gap-2 text-[12px] text-ink-muted">
      <label htmlFor={id}>Business</label>
      <Select id={id} className="h-7 w-44 text-[12px]" value={value} onChange={(e) => onChange(e.target.value)}>
        {profiles.map((p) => (
          <option key={p.id} value={p.id}>
            {p.name}
            {p.isDefault ? ' (default)' : ''}
          </option>
        ))}
      </Select>
    </div>
  );
}
