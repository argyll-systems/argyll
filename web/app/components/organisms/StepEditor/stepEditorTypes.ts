import type { AttributeRole, InputCollect } from "@/app/api";
import type { FlowInputOption } from "@/utils/flowPlanAttributeOptions";

export type AttributeRoleType = `${AttributeRole}`;

export interface FlowMappingOptions {
  options: readonly (FlowInputOption | string)[];
  used: ReadonlyMap<string, string>;
}

export type AttributeSettingField =
  "collect" | "match" | "default" | "mapping" | "compensated";

export interface Label {
  id: string;
  key: string;
  value: string;
}

export interface Attribute {
  id: string;
  role: AttributeRoleType;
  name: string;
  collect?: InputCollect;
  defaultValue?: string;
  deadline?: number;
  forEach?: boolean;
  matchLanguage?: string;
  matchScript?: string;
  metaKey?: string;
  feedId?: string;
  metricLanguage?: string;
  metricScript?: string;
  mappingName?: string;
  mappingLanguage?: string;
  mappingScript?: string;
  compensated?: boolean;
  validationError?: string;
}

export type UpdateAttribute = (
  id: string,
  field: keyof Attribute,
  value: Attribute[keyof Attribute]
) => void;

export interface ValidationError {
  key: string;
  vars?: Record<string, string>;
}

export interface AttributeIndex {
  index: number;
  timestamp: number;
}
