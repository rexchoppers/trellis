import type { config } from '@/lib/models';
import { cn } from '@/lib/utils';
import { Select } from './shared';

type Options = [string, string][];

const MODELS: Options = [
  ['fable', 'Fable'],
  ['opus', 'Opus'],
  ['sonnet', 'Sonnet'],
  ['haiku', 'Haiku'],
];
const EFFORTS: Options = [
  ['low', 'Low'],
  ['medium', 'Medium'],
  ['high', 'High'],
  ['xhigh', 'Extra high'],
  ['max', 'Max'],
];

export const NO_CHOICE: config.ModelChoice = { model: '', effort: '' };

// What is used where the first names nothing. The order: agent file, project, your defaults, Claude Code's settings.
export const inheritedChoice = (first: config.ModelChoice | undefined, then: config.ModelChoice): config.ModelChoice => ({
  model: first?.model || then.model,
  effort: first?.effort || then.effort,
});

// An agent file may name a full model id, which is shown as written.
const withDefault = (options: Options, inherited: string): Options => {
  const name = options.find(([value]) => value === inherited)?.[1] ?? inherited;
  return [['', name ? `Default (${name})` : 'Default'], ...options];
};

export function ModelPicker({
  id,
  value,
  inherited = NO_CHOICE,
  onChange,
  className,
}: {
  id: string;
  value: config.ModelChoice;
  inherited?: config.ModelChoice;
  onChange: (value: config.ModelChoice) => void;
  className?: string;
}) {
  return (
    <div className={cn('sign flex flex-wrap gap-x-4 gap-y-1 text-[11px] text-muted-foreground', className)}>
      <Select id={`${id}-model`} label="Model" value={value.model} onChange={(model) => onChange({ ...value, model })} options={withDefault(MODELS, inherited.model)} />
      <Select id={`${id}-effort`} label="Effort" value={value.effort} onChange={(effort) => onChange({ ...value, effort })} options={withDefault(EFFORTS, inherited.effort)} />
    </div>
  );
}
