import { AttributeSpec, AttributeRole, isProducerRole } from "@/app/api";

export interface HandlePosition {
  id: string;
  top: number;
  argName: string;
  handleType: "input" | "output";
}

export interface HandlePositions {
  required: HandlePosition[];
  optional: HandlePosition[];
  output: HandlePosition[];
}

export interface AttributeGroups {
  required: string[];
  optional: string[];
  output: string[];
}

/**
 * Groups Attributes by their role (required, optional, output)
 * Returns sorted arrays for each type
 */
export const groupAttributesByRole = (
  attributes: Record<string, AttributeSpec>
): AttributeGroups => {
  const sortedAttrs = Object.entries(attributes || {}).sort(([a], [b]) =>
    a.localeCompare(b)
  );

  return {
    required: sortedAttrs
      .filter(([_, spec]) => spec.role === AttributeRole.Required)
      .map(([name]) => name),
    optional: sortedAttrs
      .filter(([_, spec]) => spec.role === AttributeRole.Optional)
      .map(([name]) => name),
    output: sortedAttrs
      .filter(([_, spec]) => isProducerRole(spec.role))
      .map(([name]) => name),
  };
};

/**
 * Generates a unique handle ID based on type and name
 */
export const generateHandleId = (type: string, name: string): string => {
  return type === "output" ? `output-${name}` : `input-${type}-${name}`;
};

export const buildProvenanceMap = (
  flowState?: Record<string, { step?: string }[]>
): Map<string, Set<string>> => {
  const map = new Map<string, Set<string>>();
  for (const [name, values] of Object.entries(flowState ?? {})) {
    const producers = new Set<string>();
    for (const value of values) {
      if (value.step) producers.add(value.step);
    }
    if (producers.size) map.set(name, producers);
  }
  return map;
};
