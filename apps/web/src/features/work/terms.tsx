import { Select } from '@/components/ui/controls';

// Billing terms shared by contracts and projects.

export const billingFrequencies = [
  { value: 'weekly', label: 'Weekly' },
  { value: 'biweekly', label: 'Every two weeks' },
  { value: 'monthly', label: 'Monthly' },
  { value: 'quarterly', label: 'Quarterly' },
  { value: 'milestone', label: 'By milestone' },
  { value: 'one_off', label: 'Once' },
] as const;

export const rateUnits = [
  { value: 'hour', label: 'per hour' },
  { value: 'day', label: 'per day' },
  { value: 'week', label: 'per week' },
  { value: 'month', label: 'per month' },
  { value: 'project', label: 'per project' },
  { value: 'item', label: 'per item' },
] as const;

export function frequencyLabel(v: string): string {
  return billingFrequencies.find((f) => f.value === v)?.label ?? v;
}

export function rateUnitLabel(v: string): string {
  return rateUnits.find((u) => u.value === v)?.label ?? (v ? `per ${v}` : '');
}

export function BillingFrequencySelect({
  value,
  onChange,
  label = 'Billing frequency',
}: {
  value: string;
  onChange: (v: string) => void;
  label?: string;
}) {
  return (
    <Select value={value} onChange={(e) => onChange(e.target.value)} aria-label={label}>
      <option value="">Not set</option>
      {billingFrequencies.map((f) => (
        <option key={f.value} value={f.value}>
          {f.label}
        </option>
      ))}
    </Select>
  );
}

export function RateUnitSelect({ value, onChange }: { value: string; onChange: (v: string) => void }) {
  return (
    <Select value={value} onChange={(e) => onChange(e.target.value)} aria-label="Rate per">
      <option value="">Not set</option>
      {rateUnits.map((u) => (
        <option key={u.value} value={u.value}>
          {u.label}
        </option>
      ))}
    </Select>
  );
}
