import { validateDefaultValue } from "@/utils/stepUtils";
import {
  canMap,
  getInnerName,
  getMappingDirection,
  isMatchableRole,
} from "./stepEditorConstants";
import { Attribute, ValidationError } from "./stepEditorTypes";

function validateAttributeRole(attr: Attribute): ValidationError | null {
  const hasMatch = isMatchableRole(attr.role) && attr.matchScript?.trim();
  if (hasMatch && !attr.matchLanguage?.trim()) {
    return {
      key: "stepEditor.matchLanguageRequired",
      vars: { name: attr.name },
    };
  }

  const hasDefaultRole = attr.role === "optional" || attr.role === "const";
  if (hasDefaultRole && attr.defaultValue) {
    const validation = validateDefaultValue(attr.defaultValue);
    if (!validation.valid) {
      return {
        key: "stepEditor.invalidDefaultValue",
        vars: {
          name: attr.name,
          reason: validation.errorKey ?? "",
        },
      };
    }
  }

  if (attr.role === "const" && !attr.defaultValue?.trim()) {
    return {
      key: "stepEditor.constDefaultRequired",
      vars: { name: attr.name },
    };
  }

  if (attr.role === "feed" && !attr.feedId?.trim()) {
    return {
      key: "stepEditor.feedIdRequired",
      vars: { name: attr.name },
    };
  }

  if (attr.role === "metric" && !attr.metricScript?.trim()) {
    return {
      key: "stepEditor.metricSelectorRequired",
      vars: { name: attr.name },
    };
  }
  return null;
}

export function findDuplicateAttributeName(
  attributes: Attribute[]
): string | undefined {
  const names = new Set<string>();
  for (const { name } of attributes) {
    if (names.has(name)) return name;
    names.add(name);
  }
  return undefined;
}

export function validateAttributesList(
  attributes: Attribute[]
): ValidationError | null {
  const name = findDuplicateAttributeName(attributes);
  if (name) return { key: "stepEditor.duplicateAttributeName", vars: { name } };
  for (const attr of attributes) {
    if (!attr.name.trim()) {
      return { key: "stepEditor.attributeNameRequired" };
    }

    const roleError = validateAttributeRole(attr);
    if (roleError) return roleError;
  }
  return null;
}

export function validateMappings(
  attributes: Attribute[]
): ValidationError | null {
  const mappingNames = { input: new Set<string>(), output: new Set<string>() };

  for (const attr of attributes) {
    const mappingScript = attr.mappingScript?.trim() || "";
    const mappingLanguage = attr.mappingLanguage?.trim() || "";

    const hasMapping = Boolean(attr.mappingName?.trim() || mappingScript);
    if (hasMapping && !canMap(attr.role)) {
      return {
        key: "stepEditor.constMappingNotAllowed",
        vars: { name: attr.name },
      };
    }

    if (mappingScript && !mappingLanguage) {
      return {
        key: "stepEditor.mappingLanguageRequired",
        vars: { name: attr.name },
      };
    }

    const direction = getMappingDirection(attr.role);
    if (!direction) continue;
    const mappingName = getInnerName(attr);
    const bucket = mappingNames[direction];
    if (bucket.has(mappingName)) {
      return {
        key: "stepEditor.duplicateMappingName",
        vars: { name: mappingName },
      };
    }
    bucket.add(mappingName);
  }

  return null;
}
