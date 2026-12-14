import { useCallback, useRef, useState } from "react";
import { SCRIPT_LANGUAGE_ARGYLL, Step } from "@/app/api";
import {
  Attribute,
  AttributeRoleType,
  buildAttributesFromStep,
} from "./stepEditorUtils";
import { isMatchableRole } from "./stepEditorConstants";
import { validateDefaultValue } from "@/utils/stepUtils";

interface FieldUpdate {
  field: keyof Attribute;
  value: any;
}

const applyAttributeFieldSideEffects = (
  updated: Attribute,
  update: FieldUpdate,
  t: (key: string) => string
): Attribute => {
  const { field, value } = update;
  const isDefaultEdit =
    field === "defaultValue" &&
    (updated.role === "optional" || updated.role === "const");
  if (isDefaultEdit && updated.defaultValue) {
    const validation = validateDefaultValue(updated.defaultValue);
    updated.validationError = validation.valid
      ? undefined
      : t(validation.errorKey ?? "");
  }

  if (field === "role") {
    if (value !== "optional" && value !== "const") {
      updated.validationError = undefined;
    }
    if (!isMatchableRole(value)) {
      updated.matchLanguage = undefined;
      updated.matchScript = undefined;
    }
    if (value === "const") {
      updated.collect = "first";
    }
    const isUncollected =
      value === "output" ||
      value === "meta" ||
      value === "feed" ||
      value === "metric";
    if (isUncollected) {
      updated.forEach = false;
      updated.collect = "first";
    }
    if (value === "metric") {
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

  const isSingleCollect =
    field === "collect" && value !== "all" && value !== "some";
  if (isSingleCollect) {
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

  const updateAttribute = useCallback(
    (id: string, field: keyof Attribute, value: any) => {
      setAttributes((current) =>
        current.map((attr) => {
          if (attr.id !== id) return attr;
          return applyAttributeFieldSideEffects(
            { ...attr, [field]: value },
            { field, value },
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
