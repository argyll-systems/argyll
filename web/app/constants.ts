import { SCRIPT_LANGUAGE_ARGYLL, SCRIPT_LANGUAGE_LUA } from "@/app/api/types";

export const SCRIPT_LANGUAGE_OPTIONS = [
  { value: SCRIPT_LANGUAGE_ARGYLL, labelKey: "script.language.argyll" },
  { value: SCRIPT_LANGUAGE_LUA, labelKey: "script.language.lua" },
];

export const STEP_TYPE_ORDER = {
  collector: 1,
  processor: 2,
  resolver: 3,
  standalone: 4,
} as const;
