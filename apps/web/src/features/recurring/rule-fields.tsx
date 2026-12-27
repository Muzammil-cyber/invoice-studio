import { Select } from '@/components/ui/controls';
import { FormField, TextInput } from '@/components/ui/form';
import {
  type EndKind,
  frequencyOf,
  type Repeats,
  type RuleForm,
  repeatOptions,
  type Unit,
  unitOptions,
  usesDayOfMonth,
} from './model';

const days = Array.from({ length: 31 }, (_, i) => String(i + 1));

/** Frequency, day, start and end of a schedule. */
export function RuleFields({
  rule,
  onChange,
  errors,
}: {
  rule: RuleForm;
  onChange: (r: RuleForm) => void;
  errors: Record<string, string>;
}) {
  const set = <K extends keyof RuleForm>(k: K, v: RuleForm[K]) => onChange({ ...rule, [k]: v });
  return (
    <div className="grid gap-3">
      <div className="grid gap-3 sm:grid-cols-2">
        <FormField label="Repeats" error={errors.frequency}>
          <Select value={rule.repeats} onChange={(e) => set('repeats', e.target.value as Repeats)}>
            {repeatOptions.map((f) => (
              <option key={f.value} value={f.value}>
                {f.label}
              </option>
            ))}
          </Select>
        </FormField>
        {rule.repeats === 'custom' && (
          <FormField label="Every" error={errors.interval}>
            <div className="flex gap-2">
              <TextInput
                aria-label="Repeat every"
                inputMode="numeric"
                className="w-20"
                value={rule.every}
                onChange={(e) => set('every', e.target.value)}
              />
              <Select aria-label="Unit" value={rule.unit} onChange={(e) => set('unit', e.target.value as Unit)}>
                {unitOptions.map((u) => (
                  <option key={u.value} value={u.value}>
                    {u.label}
                  </option>
                ))}
              </Select>
            </div>
          </FormField>
        )}
        {!usesDayOfMonth(rule) ? (
          <p className="self-end pb-2 text-[12px] text-ink-muted">
            {frequencyOf(rule) === 'weekly' ? 'Runs on the start date’s weekday.' : 'Counted from the start date.'}
          </p>
        ) : (
          <FormField label="On" error={errors.dayOfMonth ?? errors.lastDayOfMonth}>
            <Select aria-label="Day of the month" value={rule.day} onChange={(e) => set('day', e.target.value)}>
              {days.map((d) => (
                <option key={d} value={d}>
                  Day {d}
                </option>
              ))}
              <option value="last">Last day of the month</option>
            </Select>
          </FormField>
        )}
      </div>
      <div className="grid gap-3 sm:grid-cols-2">
        <FormField
          label="Starting"
          error={errors.startDate}
          help={
            rule.repeats === 'custom' || rule.repeats === 'quarterly' || rule.repeats === 'yearly'
              ? 'Repeats are counted from here.'
              : undefined
          }
        >
          <TextInput type="date" value={rule.startDate} onChange={(e) => set('startDate', e.target.value)} />
        </FormField>
        <FormField label="Ends" error={errors.endDate ?? errors.maxRuns}>
          <div className="flex gap-2">
            <Select
              aria-label="Ends"
              className="w-32"
              value={rule.end}
              onChange={(e) => set('end', e.target.value as EndKind)}
            >
              <option value="never">Never</option>
              <option value="date">On a date</option>
              <option value="count">After</option>
            </Select>
            {rule.end === 'date' && (
              <TextInput
                type="date"
                aria-label="End date"
                value={rule.endDate}
                onChange={(e) => set('endDate', e.target.value)}
              />
            )}
            {rule.end === 'count' && (
              <TextInput
                aria-label="Number of drafts"
                inputMode="numeric"
                placeholder="12"
                className="w-20"
                value={rule.maxRuns}
                onChange={(e) => set('maxRuns', e.target.value)}
              />
            )}
            {rule.end === 'count' && <span className="self-center text-[12px] text-ink-muted">drafts</span>}
          </div>
        </FormField>
      </div>
    </div>
  );
}
