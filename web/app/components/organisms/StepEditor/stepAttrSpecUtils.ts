import {
  AttributeRole,
  AttributeSpec,
  MappingConfig,
  OptionalConfig,
  SCRIPT_LANGUAGE_ARGYLL,
} from "@/app/api";
import { canForEach } from "@/utils/stepUtils";
import { canCollect, isMatchableRole } from "./stepEditorConstants";
import type { Attribute } from "./stepEditorTypes";

function buildInputAttrSpec(a: Attribute): OptionalConfig | undefined {
  const input: OptionalConfig = {};
  if (a.collect && a.collect !== "first") input.collect = a.collect;
  if (a.forEach && canForEach(a.collect)) input.for_each = true;
  const mapping = buildMappingConfig(a);
  if (mapping) input.mapping = mapping;
  if (a.role === "optional") {
    const value = a.defaultValue?.trim();
    if (value) input.default = value;
    if (a.deadline) input.deadline = a.deadline;
  }
  return Object.keys(input).length ? input : undefined;
}

function buildMappingConfig(a: Attribute): MappingConfig | undefined {
  const mappingName = a.mappingName?.trim();
  const mappingScript = a.mappingScript?.trim();
  if (!mappingName && !mappingScript) return undefined;
  const config: MappingConfig = {};
  if (mappingName) config.name = mappingName;
  if (mappingScript) {
    config.selector = {
      language: a.mappingLanguage?.trim() || SCRIPT_LANGUAGE_ARGYLL,
      source: mappingScript,
    };
  }
  return config;
}

export function createStepAttributes(
  attributes: Attribute[]
): Record<string, AttributeSpec> {
  const stepAttributes: Record<string, AttributeSpec> = Object.create(null);
  attributes.forEach((a) => {
    const spec: AttributeSpec = { role: a.role as AttributeRole };
    if (a.compensated) spec.compensated = true;

    if (canCollect(a.role)) {
      const input = buildInputAttrSpec(a);
      if (input) spec[a.role] = input;
    } else if (a.role === "const") {
      if (a.defaultValue?.trim()) spec.const = { value: a.defaultValue.trim() };
    } else if (a.role === "meta") {
      if (a.metaKey?.trim()) spec.meta = { key: a.metaKey.trim() };
    } else if (a.role === "feed") {
      if (a.feedId?.trim()) spec.feed = { id: a.feedId.trim() };
    } else if (a.role === "output") {
      const mapping = buildMappingConfig(a);
      if (mapping) spec.output = { mapping };
    } else if (a.role === "metric") {
      const source = a.metricScript?.trim();
      if (source) {
        spec.metric = {
          selector: {
            language: a.metricLanguage?.trim() || SCRIPT_LANGUAGE_ARGYLL,
            source,
          },
        };
      }
    }
    const match = a.matchScript?.trim();
    if (isMatchableRole(a.role) && match) {
      spec.match = {
        language: a.matchLanguage?.trim() || SCRIPT_LANGUAGE_ARGYLL,
        source: match,
      };
    }

    stepAttributes[a.name] = spec;
  });
  return stepAttributes;
}
