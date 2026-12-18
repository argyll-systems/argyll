import { useCallback, useRef, useState } from "react";
import { SCRIPT_LANGUAGE_ARGYLL, Step } from "@/app/api";
import {
  Attribute,
  AttributeRoleType,
  buildAttributesFromStep,
} from "./stepEditorUtils";
import type { UpdateAttribute } from "./stepEditorTypes";
import { canCollect, isMatchableRole } from "./stepEditorConstants";
import { canForEach, validateDefaultValue } from "@/utils/stepUtils";

const applyAttributeFieldSideEffects = (
  updated: Attribute,
  field: keyof Attribute,
  t: (key: string) => string
): Attribute => {
  const { role } = updated;
  const isDefaultEdit =
    (field === "defaultValue" || field === "role") &&
    (role === "optional" || role === "const");
  if (isDefaultEdit) {
    const validation = validateDefaultValue(updated.defaultValue ?? "");
    updated.validationError = validation.valid
      ? undefined
      : t(validation.errorKey ?? "");
  }

  if (field === "role") {
    if (role !== "optional" && role !== "const") {
      updated.validationError = undefined;
    }
    if (!isMatchableRole(role)) {
      updated.matchLanguage = undefined;
      updated.matchScript = undefined;
    }
    if (!canCollect(role)) {
      updated.forEach = false;
      updated.collect = "first";
    }
    if (role === "metric") {
      updated.compensated = false;
    }
  }

  const isFirstMatch =
    field === "matchScript" &&
    isMatchableRole(updated.role) &&
    !updated.matchLanguage;
  if (isFirstMatch) {
    updated.matchLanguage = SCRIPT_LANGUAGE_ARGYLL;
  }

  if (field === "collect" && !canForEach(updated.collect)) {
    updated.forEach = false;
  }

  return updated;
};

export function useAttributeList(
  step: Step | null,
  t: (key: string) => string
) {
  const [attributes, setAttributes] = useState<Attribute[]>(() =>
    buildAttributesFromStep(step)
  );
  const attributeCounterRef = useRef(0);

  const addAttribute = useCallback(() => {
    setAttributes((current) => [
      ...current,
      {
        id: `attr-${++attributeCounterRef.current}`,
        role: "required" as AttributeRoleType,
        name: "",
      },
    ]);
  }, []);

  const updateAttribute = useCallback<UpdateAttribute>(
    (id, field, value) => {
      setAttributes((current) =>
        current.map((attr) => {
          if (attr.id !== id) return attr;
          return applyAttributeFieldSideEffects(
            { ...attr, [field]: value },
            field,
            t
          );
        })
      );
    },
    [t]
  );

  const removeAttribute = useCallback((id: string) => {
    setAttributes((current) => current.filter((attr) => attr.id !== id));
  }, []);

  const resetAttributes = useCallback((nextStep: Step | null) => {
    setAttributes(buildAttributesFromStep(nextStep));
  }, []);

  const clearCompensated = useCallback(() => {
    setAttributes((current) =>
      current.map((attr) =>
        attr.compensated ? { ...attr, compensated: undefined } : attr
      )
    );
  }, []);

  return {
    attributes,
    addAttribute,
    updateAttribute,
    removeAttribute,
    resetAttributes,
    clearCompensated,
  };
}
