import React from "react";
import { META_KEYS } from "@/app/api";
import { useFeeds } from "@/app/store/flowStore";
import MetricSelectorInput from "@/app/components/molecules/MetricSelectorInput";
import PresetSelectInput from "@/app/components/molecules/PresetSelectInput";
import { useT } from "@/app/i18n";
import { IconAttributeFeed, IconAttributeMeta } from "@/utils/iconRegistry";
import formStyles from "./StepEditorForm.module.css";
import type { Attribute, UpdateAttribute } from "./stepEditorTypes";
import AttributeValueInput from "./AttributeValueInput";

interface AttributeValueControlsProps {
  attr: Attribute;
  onUpdateAttribute: UpdateAttribute;
}

const FeedControl: React.FC<AttributeValueControlsProps> = ({
  attr,
  onUpdateAttribute,
}) => {
  const t = useT();
  const feeds = useFeeds();
  return (
    <PresetSelectInput
      ariaLabel={t("stepEditor.feedSelect")}
      className={formStyles.sourceSelectInput}
      Icon={IconAttributeFeed}
      onChange={(feedId) => onUpdateAttribute(attr.id, "feedId", feedId)}
      presets={feeds.map((feed) => ({ value: feed.id, label: feed.name }))}
      placeholder={t("stepEditor.feedIdPlaceholder")}
      emptyLabel={t("stepEditor.feedNoneRegistered")}
      value={attr.feedId || ""}
    />
  );
};

const AttributeValueControls: React.FC<AttributeValueControlsProps> = ({
  attr,
  onUpdateAttribute,
}) => {
  const t = useT();
  return (
    <>
      {attr.role === "meta" && (
        <PresetSelectInput
          ariaLabel={t("stepEditor.metaKeySelect")}
          className={formStyles.argValueInput}
          Icon={IconAttributeMeta}
          onChange={(key) => onUpdateAttribute(attr.id, "metaKey", key)}
          presets={META_KEYS.map((key) => ({
            value: key,
            label: t(`stepEditor.metaKey.${key}`),
          }))}
          placeholder={t("stepEditor.metaKeyPlaceholder")}
          value={attr.metaKey || ""}
        />
      )}
      {attr.role === "metric" && (
        <MetricSelectorInput
          className={formStyles.sourceSelectInput}
          language={attr.metricLanguage}
          script={attr.metricScript}
          onLanguageChange={(language) =>
            onUpdateAttribute(attr.id, "metricLanguage", language)
          }
          onScriptChange={(script) =>
            onUpdateAttribute(attr.id, "metricScript", script)
          }
        />
      )}
      {attr.role === "feed" && (
        <FeedControl attr={attr} onUpdateAttribute={onUpdateAttribute} />
      )}
      {attr.role === "const" && (
        <AttributeValueInput
          attr={attr}
          onUpdateAttribute={onUpdateAttribute}
        />
      )}
    </>
  );
};

export default AttributeValueControls;
