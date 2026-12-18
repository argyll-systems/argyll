import { AttributeRole, AttributeSpec, Step } from "@/app/api";
import { getSortedAttributes } from "@/utils/stepUtils";
import type { Attribute, AttributeIndex } from "./stepEditorTypes";

function buildSingleAttribute(
  name: string,
  spec: AttributeSpec,
  idx: AttributeIndex
): Attribute {
  const { index, timestamp } = idx;
  const inputConfig =
    spec.role === AttributeRole.Required
      ? spec.required
      : spec.role === AttributeRole.Optional
        ? spec.optional
        : undefined;
  const mappingConfig =
    spec.role === AttributeRole.Output
      ? spec.output?.mapping
      : inputConfig?.mapping;
  const metricSelector =
    spec.role === AttributeRole.Metric ? spec.metric?.selector : undefined;

  return {
    id: `${spec.role}-${index}-${timestamp}`,
    role: spec.role,
    name,
    defaultValue:
      spec.role === AttributeRole.Optional && spec.optional?.default
        ? spec.optional.default
        : spec.role === AttributeRole.Const && spec.const?.value
          ? spec.const.value
          : undefined,
    deadline:
      spec.role === AttributeRole.Optional && spec.optional?.deadline
        ? spec.optional.deadline
        : undefined,
    collect: inputConfig?.collect || "first",
    forEach: inputConfig?.for_each || false,
    matchLanguage: spec.match?.language,
    matchScript: spec.match?.source,
    metaKey: spec.role === AttributeRole.Meta ? spec.meta?.key : undefined,
    feedId: spec.role === AttributeRole.Feed ? spec.feed?.id : undefined,
    metricLanguage: metricSelector?.language,
    metricScript: metricSelector?.source,
    mappingName: mappingConfig?.name,
    mappingLanguage: mappingConfig?.selector?.language,
    mappingScript: mappingConfig?.selector?.source,
    compensated: spec.compensated,
  };
}

export function buildAttributesFromStep(step: Step | null): Attribute[] {
  if (!step) return [];
  const timestamp = Date.now();
  return getSortedAttributes(step.attributes || {}).map(
    ({ name, spec }, index) =>
      buildSingleAttribute(name, spec, { index, timestamp })
  );
}
