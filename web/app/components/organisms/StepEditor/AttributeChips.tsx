import React from "react";
import { SCRIPT_LANGUAGE_ARGYLL } from "@/app/api";
import ChipButton from "@/app/components/atoms/ChipButton";
import CollectIcon from "@/app/components/atoms/CollectIcon";
import { SCRIPT_LANGUAGE_OPTIONS } from "@/app/constants";
import { useLocaleMs, formatDuration } from "@/app/hooks/useLocaleMs";
import { useHorizontalScrollFade } from "@/app/hooks/useScrollFade";
import { useT } from "@/app/i18n";
import {
  IconAttributeMatch,
  IconAttributeStatusDefaulted,
  IconCompensate,
  IconDuration,
  IconMapping,
} from "@/utils/iconRegistry";
import { canForEach } from "@/utils/stepUtils";
import { canCollect, canMap, isMatchableRole } from "./stepEditorConstants";
import type { Attribute, AttributeSettingField } from "./stepEditorTypes";
import styles from "./AttributeChips.module.css";

interface AttributeChipsProps {
  attr: Attribute;
  onOpen: (field: AttributeSettingField) => void;
}

const joinParts = (...parts: (string | undefined)[]) =>
  parts.filter(Boolean).join(" · ");

const handleChipFocus = ({
  target,
  currentTarget,
}: React.FocusEvent<HTMLDivElement>) => {
  if (!target.matches(":focus-visible")) return;
  target.scrollIntoView({
    block: "nearest",
    inline:
      target.offsetWidth > currentTarget.clientWidth ? "start" : "nearest",
  });
};

const AttributeChips: React.FC<AttributeChipsProps> = ({ attr, onOpen }) => {
  const t = useT();
  const { ms } = useLocaleMs();
  const { scrollRef, showLeftFade, showRightFade } = useHorizontalScrollFade();
  const { role, collect, deadline } = attr;
  const match = attr.matchScript?.trim();
  const defaultValue = attr.defaultValue?.trim();
  const name = attr.mappingName?.trim();
  const script = attr.mappingScript?.trim();
  const hasCollect = canCollect(role) && collect && collect !== "first";
  const hasDefault = role === "optional" && Boolean(defaultValue || deadline);
  const hasMapping = canMap(role) && Boolean(name || script);
  const DefaultIcon = defaultValue
    ? IconAttributeStatusDefaulted
    : IconDuration;
  const mappingKey =
    role === "output"
      ? "stepEditor.chip.mappingFrom"
      : "stepEditor.chip.mappingName";
  const languageSuffix = (language?: string) => {
    if (!language || language === SCRIPT_LANGUAGE_ARGYLL) return "";
    const option = SCRIPT_LANGUAGE_OPTIONS.find((o) => o.value === language);
    return option ? ` (${t(option.labelKey)})` : "";
  };

  return (
    <div
      ref={scrollRef}
      className={styles.chips}
      data-fade-left={showLeftFade || undefined}
      data-fade-right={showRightFade || undefined}
      onFocus={handleChipFocus}
    >
      {hasCollect && (
        <ChipButton
          icon={<CollectIcon collect={collect} className={styles.icon} />}
          onClick={() => onOpen("collect")}
        >
          {joinParts(
            t("stepEditor.chip.collect", {
              mode: t(`stepEditor.collect.${collect}`).toLowerCase(),
            }),
            attr.forEach && canForEach(collect)
              ? t("stepEditor.chip.forEach")
              : undefined
          )}
        </ChipButton>
      )}
      {isMatchableRole(role) && match && (
        <ChipButton
          icon={<IconAttributeMatch className={styles.icon} />}
          truncate
          onClick={() => onOpen("match")}
        >
          {t("stepEditor.chip.match", { script: match }) +
            languageSuffix(attr.matchLanguage)}
        </ChipButton>
      )}
      {hasDefault && (
        <ChipButton
          icon={<DefaultIcon className={styles.icon} />}
          truncate={Boolean(defaultValue)}
          onClick={() => onOpen("default")}
        >
          {joinParts(
            defaultValue &&
              t("stepEditor.chip.default", { value: defaultValue }),
            deadline
              ? t("stepEditor.chip.deadline", {
                  duration: formatDuration(ms, deadline),
                })
              : undefined
          )}
        </ChipButton>
      )}
      {hasMapping && (
        <ChipButton
          icon={<IconMapping className={styles.icon} />}
          truncate
          onClick={() => onOpen("mapping")}
        >
          {joinParts(
            name && t(mappingKey, { name }),
            script &&
              t("stepEditor.chip.mappingScript", { script }) +
                languageSuffix(attr.mappingLanguage)
          )}
        </ChipButton>
      )}
      {attr.compensated && (
        <ChipButton
          icon={<IconCompensate className={styles.icon} />}
          onClick={() => onOpen("compensated")}
        >
          {t("stepEditor.chip.compensated")}
        </ChipButton>
      )}
    </div>
  );
};

export default AttributeChips;
