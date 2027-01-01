import {
  Step,
  AttributeRole,
  AttributeSpec,
  InputCollect,
  MappingConfig,
  isProducerRole,
  ScriptConfig,
} from "@/app/api";
import { STEP_TYPE_ORDER } from "@/app/constants";
import type { ArgType } from "@/utils/iconRegistry";

export type StepType = "resolver" | "processor" | "collector" | "standalone";

export interface OrderedAttribute {
  name: string;
  spec: AttributeSpec;
}

export const ROLE_ARG_TYPE: Record<AttributeRole, ArgType> = {
  required: "required",
  optional: "optional",
  const: "const",
  meta: "meta",
  feed: "feed",
  output: "output",
  metric: "metric",
};

export const getSortedAttributes = (
  attributes: Record<string, AttributeSpec>
): OrderedAttribute[] => {
  const sortedByName = Object.entries(attributes)
    .sort(([a], [b]) => a.localeCompare(b))
    .map(([name, spec]) => ({ name, spec }));

  return [
    ...sortedByName.filter((a) => a.spec.role === AttributeRole.Required),
    ...sortedByName.filter((a) => a.spec.role === AttributeRole.Const),
    ...sortedByName.filter((a) => a.spec.role === AttributeRole.Optional),
    ...sortedByName.filter((a) => a.spec.role === AttributeRole.Meta),
    ...sortedByName.filter((a) => a.spec.role === AttributeRole.Feed),
    ...sortedByName.filter((a) => a.spec.role === AttributeRole.Output),
    ...sortedByName.filter((a) => a.spec.role === AttributeRole.Metric),
  ];
};

const SPEC_PREVIEWS: Partial<
  Record<AttributeRole, (spec: AttributeSpec) => string | undefined>
> = {
  [AttributeRole.Optional]: (spec) => spec.optional?.default,
  [AttributeRole.Const]: (spec) => spec.const?.value,
  [AttributeRole.Meta]: (spec) => spec.meta?.key,
  [AttributeRole.Feed]: (spec) => spec.feed?.id,
  [AttributeRole.Metric]: (spec) => spec.metric?.selector?.source,
};

export const getSpecPreview = (spec: AttributeSpec): string | undefined =>
  SPEC_PREVIEWS[spec.role]?.(spec) || undefined;

interface ValidationResult {
  valid: boolean;
  errorKey?: string;
  errorVars?: Record<string, string>;
}

export const validateDefaultValue = (value: string): ValidationResult => {
  if (!value.trim()) {
    return { valid: true };
  }
  try {
    JSON.parse(value.trim());
  } catch {
    return { valid: false, errorKey: "validation.jsonInvalid" };
  }
  return { valid: true };
};

export const getStepType = (step: Step): StepType => {
  if (!step.attributes) return "standalone";

  const hasRequiredInputs = Object.values(step.attributes).some(
    (attr) => attr.role === AttributeRole.Required
  );
  const hasOutputs = Object.values(step.attributes).some((attr) =>
    isProducerRole(attr.role)
  );

  if (hasOutputs && !hasRequiredInputs) return "resolver";
  if (!hasOutputs && hasRequiredInputs) return "collector";
  if (hasOutputs && hasRequiredInputs) return "processor";
  return "standalone";
};

// the engine rejects for_each unless collect gathers several values
export const canForEach = (collect?: InputCollect): boolean =>
  collect === "all" || collect === "some" || collect === "any";

export type AttributeModifier =
  | { kind: "collect"; collect?: InputCollect; forEach?: boolean }
  | { kind: "match"; script: ScriptConfig }
  | { kind: "deadline"; deadline: number }
  | { kind: "mapping"; mapping: MappingConfig; isOutput: boolean };

export const getAttributeModifiers = (
  spec: AttributeSpec
): AttributeModifier[] => {
  const modifiers: AttributeModifier[] = [];
  const input = spec.required ?? spec.optional;
  const collect = input?.collect === "first" ? undefined : input?.collect;
  if (collect || input?.for_each) {
    modifiers.push({ kind: "collect", collect, forEach: input?.for_each });
  }
  if (spec.match) modifiers.push({ kind: "match", script: spec.match });
  const deadline = spec.optional?.deadline;
  if (deadline) modifiers.push({ kind: "deadline", deadline });
  const mapping = (input ?? spec.output)?.mapping;
  if (mapping?.name || mapping?.selector?.source) {
    modifiers.push({
      kind: "mapping",
      mapping,
      isOutput: spec.role === AttributeRole.Output,
    });
  }
  return modifiers;
};

export const sortStepsByType = (steps: Step[]): Step[] => {
  return [...steps].sort((a, b) => {
    const aType = getStepType(a);
    const bType = getStepType(b);
    const orderDiff = STEP_TYPE_ORDER[aType] - STEP_TYPE_ORDER[bType];
    if (orderDiff !== 0) return orderDiff;
    return a.name.localeCompare(b.name);
  });
};
