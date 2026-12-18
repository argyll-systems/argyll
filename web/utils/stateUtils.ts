import { ExecutionPlan } from "@/app/api";

export const isDefaultValue = (value: any): boolean => {
  if (value === "" || value === null) return true;
  if (value === false) return true;
  if (value === 0) return true;
  if (typeof value === "object") {
    if (Array.isArray(value)) {
      return value.length === 0;
    }
    return Object.keys(value).length === 0;
  }
  return false;
};

export const parseStateDraft = (
  stateJson: string
): Record<string, any> | null => {
  try {
    const parsed = JSON.parse(stateJson);
    if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) {
      return null;
    }
    return parsed;
  } catch {
    return null;
  }
};

export const parseState = (stateJson: string): Record<string, any> =>
  parseStateDraft(stateJson) ?? {};

export const filterDefaultValues = (
  state: Record<string, any>
): Record<string, any> => {
  const filtered: Record<string, any> = Object.create(null);

  Object.keys(state).forEach((key) => {
    if (state[key] === "") return;
    if (Array.isArray(state[key]) || !isDefaultValue(state[key])) {
      filtered[key] = state[key];
    }
  });

  return filtered;
};

export const addRequiredDefaults = (
  state: Record<string, any>,
  executionPlan: ExecutionPlan
): Record<string, any> => {
  const result = Object.assign(Object.create(null), state);

  const requiredNames = [...(executionPlan.required || [])].sort((a, b) =>
    a.localeCompare(b)
  );

  requiredNames.forEach((name) => {
    if (!Object.hasOwn(result, name)) {
      result[name] = "";
    }
  });

  return result;
};
