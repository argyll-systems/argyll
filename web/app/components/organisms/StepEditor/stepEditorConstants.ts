import {
  AgentConfig,
  AttributeRole,
  SCRIPT_LANGUAGE_ARGYLL,
  SCRIPT_LANGUAGE_LUA,
} from "@/app/api";
import { Attribute, AttributeRoleType } from "./stepEditorTypes";

export const DEFAULT_AGENT_MAX_TURNS = 4;
export const DEFAULT_AGENT_MAX_TOKENS = 1024;

export const EMPTY_AGENT: AgentConfig = {
  provider: "",
  model: "",
  prologue: "",
  max_turns: DEFAULT_AGENT_MAX_TURNS,
  max_tokens: DEFAULT_AGENT_MAX_TOKENS,
};

export const ATTRIBUTE_ROLE_TYPES = Object.values(AttributeRole);

export const canCollect = (
  role: AttributeRoleType
): role is "required" | "optional" =>
  role === "required" || role === "optional";

export const canMap = (role: AttributeRoleType): boolean =>
  canCollect(role) || role === "output";

export const getMappingDirection = (
  role: AttributeRoleType
): "input" | "output" | undefined => {
  if (role === "metric") return undefined;
  return role === "output" ? "output" : "input";
};

export const getInnerName = (attr: Attribute): string =>
  (canMap(attr.role) && attr.mappingName?.trim()) || attr.name.trim();

export const isMatchableRole = (role: AttributeRoleType): boolean =>
  canCollect(role) || role === "feed";

const MATCH_SCRIPT_PLACEHOLDER_KEYS: Record<string, string> = {
  [SCRIPT_LANGUAGE_ARGYLL]: "stepEditor.matchScriptPlaceholderArgyll",
  [SCRIPT_LANGUAGE_LUA]: "stepEditor.matchScriptPlaceholderLua",
};

// what a mapping script's `value` holds: the collected input before for_each
// fans it out, or the handler's raw output
export const getMappingValueHintKey = ({
  role,
  collect,
  defaultValue,
}: Attribute): string => {
  if (role === "output") return "stepEditor.scriptValue.output";
  const hasDefault = role === "optional" && defaultValue?.trim();
  switch (collect) {
    case "last":
      return hasDefault
        ? "stepEditor.scriptValue.lastOrDefault"
        : "stepEditor.scriptValue.last";
    case "some":
    case "all":
      return hasDefault
        ? "stepEditor.scriptValue.arrayOrDefault"
        : "stepEditor.scriptValue.collected";
    case "none":
      return hasDefault
        ? "stepEditor.scriptValue.defaultOnly"
        : "stepEditor.scriptValue.none";
    default:
      return hasDefault
        ? "stepEditor.scriptValue.firstOrDefault"
        : "stepEditor.scriptValue.first";
  }
};

export const getMatchScriptPlaceholderKey = (language?: string): string => {
  if (!language) {
    return MATCH_SCRIPT_PLACEHOLDER_KEYS[SCRIPT_LANGUAGE_ARGYLL];
  }

  return (
    MATCH_SCRIPT_PLACEHOLDER_KEYS[language] ||
    MATCH_SCRIPT_PLACEHOLDER_KEYS[SCRIPT_LANGUAGE_ARGYLL]
  );
};
