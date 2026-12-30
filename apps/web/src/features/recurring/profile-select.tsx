import { useListBusinessProfiles } from '@invoice-studio/api-client';
import { Select } from '@/components/ui/controls';
import { FormField } from '@/components/ui/form';
import { unwrap } from '@/lib/api';

/**
 * The business profile drafts are made from. Shown only when there is more
 * than one; an empty value means the default profile.
 */
export function ProfileSelect({
  value,
  onChange,
  error,
}: {
  value: string;
  onChange: (id: string) => void;
  error?: string;
}) {
  const q = useListBusinessProfiles();
  const data = q.data ? unwrap(q.data) : [];
  const profiles = Array.isArray(data) ? data : [];
  if (profiles.length < 2) return null;
  const selected = value || profiles.find((p) => p.isDefault)?.id;
  return (
    <FormField label="Invoice from" error={error} help="Its numbering, tax ID and receiving account are used">
      <Select value={selected} onChange={(e) => onChange(e.target.value)}>
        {profiles.map((p) => (
          <option key={p.id} value={p.id}>
            {p.name}
          </option>
        ))}
      </Select>
    </FormField>
  );
}
