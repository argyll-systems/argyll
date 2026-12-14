import React, { useCallback } from "react";
import { SCRIPT_LANGUAGE_ARGYLL } from "@/app/api";
import DurationInput from "@/app/components/molecules/DurationInput";
import MetricSelectorInput from "@/app/components/molecules/MetricSelectorInput";
import PresetSelectInput from "@/app/components/molecules/PresetSelectInput";
import ScriptLanguageInlineInput from "@/app/components/molecules/ScriptLanguageInlineInput";
import { useT } from "@/app/i18n";
import {
  IconAttributeFeed,
  IconAttributeMatch,
  IconAttributeMeta,
} from "@/utils/iconRegistry";
import formStyles from "./StepEditorForm.module.css";
import type { Attribute } from "./stepEditorUtils";
import {
  getMatchScriptPlaceholderKey,
  isMatchableRole,
} from "./stepEditorConstants";
import { useAttributeValueControls } from "./useAttributeValueControls";

interface AttributeValueControlsProps {
  attr: Attribute;
  onUpdateAttribute: (id: string, field: keyof Attribute, value: any) => void;
}

const AttributeValueControls: React.FC<AttributeValueControlsProps> = ({
  attr,
  onUpdateAttribute,
}) => {
  const t = useT();
  const { feedOptions, metaKeyOptions } = useAttributeValueControls();
  const { id } = attr;

  const handleMetaKeyChange = useCallback(
    (key: string) => onUpdateAttribute(id, "metaKey", key),
    [id, onUpdateAttribute]
  );
  const handleMetricLanguageChange = useCallback(
    (language: string) => onUpdateAttribute(id, "metricLanguage", language),
    [id, onUpdateAttribute]
  );
  const handleMetricScriptChange = useCallback(
    (script: string) => onUpdateAttribute(id, "metricScript", script),
    [id, onUpdateAttribute]
  );
  const handleMatchLanguageChange = useCallback(
    (language: string) => onUpdateAttribute(id, "matchLanguage", language),
    [id, onUpdateAttribute]
  );
  const handleMatchScriptChange = useCallback(
    (script: string) => onUpdateAttribute(id, "matchScript", script),
    [id, onUpdateAttribute]
  );
  const handleFeedChange = useCallback(
    (feedId: string) => onUpdateAttribute(id, "feedId", feedId),
    [id, onUpdateAttribute]
  );
  const handleDefaultChange = useCallback(
    (e: React.ChangeEvent<HTMLInputElement>) =>
      onUpdateAttribute(id, "defaultValue", e.target.value),
    [id, onUpdateAttribute]
  );
  const handleDeadlineChange = useCallback(
    (ms: number) => onUpdateAttribute(id, "deadline", ms || undefined),
    [id, onUpdateAttribute]
  );

  return (
    <>
      {attr.role === "meta" && (
        <PresetSelectInput
          ariaLabel={t("stepEditor.metaKeySelect")}
          className={formStyles.argValueInput}
          Icon={IconAttributeMeta}
          onChange={handleMetaKeyChange}
          presets={metaKeyOptions}
          placeholder={t("stepEditor.metaKeyPlaceholder")}
          value={attr.metaKey || ""}
        />
      )}
      {attr.role === "metric" && (
        <MetricSelectorInput
          className={formStyles.argValueInput}
          language={attr.metricLanguage}
          script={attr.metricScript}
          onLanguageChange={handleMetricLanguageChange}
          onScriptChange={handleMetricScriptChange}
        />
      )}
      {isMatchableRole(attr.role) && (
        <ScriptLanguageInlineInput
          ariaLabel={t("stepEditor.matchLanguageLabel")}
          className={formStyles.argValueInput}
          language={attr.matchLanguage || SCRIPT_LANGUAGE_ARGYLL}
          onLanguageChange={handleMatchLanguageChange}
          onScriptChange={handleMatchScriptChange}
          placeholder={t(getMatchScriptPlaceholderKey(attr.matchLanguage))}
          placeholderIcon={<IconAttributeMatch />}
          script={attr.matchScript || ""}
          title={t("stepEditor.attributeMatchTitle")}
        />
      )}
      {attr.role === "feed" && (
        <PresetSelectInput
          ariaLabel={t("stepEditor.feedSelect")}
          className={formStyles.feedSelectInput}
          Icon={IconAttributeFeed}
          onChange={handleFeedChange}
          presets={feedOptions}
          placeholder={t("stepEditor.feedIdPlaceholder")}
          emptyLabel={t("stepEditor.feedNoneRegistered")}
          value={attr.feedId || ""}
        />
      )}
      {(attr.role === "optional" || attr.role === "const") && (
        <input
          type="text"
          value={attr.defaultValue || ""}
          onChange={handleDefaultChange}
          placeholder={t("stepEditor.attributeDefaultPlaceholder")}
          className={`${formStyles.argInput} ${formStyles.argValueInput}`}
          title={t("stepEditor.attributeDefaultTitle")}
        />
      )}
      {attr.role === "optional" && (
        <DurationInput
          value={attr.deadline || 0}
          onChange={handleDeadlineChange}
          className={`${formStyles.argInput} ${formStyles.argValueInput}`}
        />
      )}
    </>
  );
};

export default AttributeValueControls;
