import React from "react";
import AttributeCollectControl from "@/app/components/molecules/AttributeCollectControl";
import DurationInput from "@/app/components/molecules/DurationInput";
import TextField from "@/app/components/molecules/TextField";
import ScriptInlineInput from "@/app/components/molecules/ScriptInlineInput";
import SegmentedGroup from "@/app/components/molecules/SegmentedGroup";
import { useT } from "@/app/i18n";
import SegmentedControl from "@/app/components/atoms/SegmentedControl";
import { IconAttributeMatch, IconMapping } from "@/utils/iconRegistry";
import AttributeValueInput from "./AttributeValueInput";
import formStyles from "./StepEditorForm.module.css";
import styles from "./AttributeSettingsPanel.module.css";
import type {
  Attribute,
  AttributeSettingField,
  FlowMappingOptions,
  UpdateAttribute,
} from "./stepEditorTypes";
import {
  canCollect,
  canMap,
  getMappingValueHintKey,
  isMatchableRole,
} from "./stepEditorConstants";
import InlineSelectDropdown, {
  type InlineSelectOption,
} from "@/app/components/molecules/InlineSelectDropdown";

interface AttributeSettingsPanelProps {
  attr: Attribute;
  panelRef: React.Ref<HTMLDivElement>;
  shouldShowCompensation: boolean;
  onCompensationChange: (isCompensated: boolean) => void;
  hasCompensationConflict: boolean;
  innerName: string;
  flowMapping?: FlowMappingOptions;
  onUpdateAttribute: UpdateAttribute;
}

interface SettingLineProps {
  field: AttributeSettingField;
  label: string;
  isShown: boolean;
  children?: React.ReactNode;
}

const SettingLine: React.FC<SettingLineProps> = ({
  field,
  label,
  isShown,
  children,
}) => {
  const t = useT();
  const labelId = React.useId();
  return (
    <div
      className={styles.line}
      data-field={isShown ? field : undefined}
      aria-hidden={!isShown || undefined}
    >
      <span id={labelId} className={styles.label}>
        {t(label)}
      </span>
      {isShown && (
        <div className={styles.cell}>
          <div
            className={styles.controls}
            role="group"
            aria-labelledby={labelId}
          >
            {children}
          </div>
        </div>
      )}
    </div>
  );
};

const AttributeSettingsPanel: React.FC<AttributeSettingsPanelProps> = ({
  attr,
  panelRef,
  shouldShowCompensation,
  onCompensationChange,
  hasCompensationConflict,
  innerName,
  flowMapping,
  onUpdateAttribute,
}) => {
  const t = useT();
  const { id } = attr;
  const mappingNameHint = attr.name?.trim() || id;
  const isOutput = attr.role === "output";
  const mappingLabel = t(
    isOutput ? "stepEditor.settings.mapFrom" : "stepEditor.settings.mapTo"
  );
  const hasMapping = canMap(attr.role);
  const mappingValueHint = t(getMappingValueHintKey(attr));

  const getFlowMappingOptions = (
    mapping: FlowMappingOptions
  ): InlineSelectOption[] => {
    const isReserved = (name: string) =>
      mapping.used.has(name) && mapping.used.get(name) !== id;
    const icon = <IconMapping className={styles.mappingIcon} />;
    const options: InlineSelectOption[] = [
      {
        value: "",
        label: mappingNameHint,
        icon,
        disabled: isReserved(mappingNameHint),
      },
    ];
    for (const option of mapping.options) {
      const name = typeof option === "string" ? option : option.name;
      if (name === mappingNameHint) continue;
      options.push({
        value: name,
        label: name,
        icon,
        highlight: typeof option !== "string" && option.required,
        disabled: isReserved(name),
      });
    }
    return options;
  };

  const mappingControls = hasMapping && (
    <>
      {flowMapping ? (
        <SegmentedGroup className={styles.mappingNameField}>
          <InlineSelectDropdown
            ariaLabel={`${mappingLabel} ${attr.mappingName || mappingNameHint}`}
            value={attr.mappingName || ""}
            options={getFlowMappingOptions(flowMapping)}
            onChange={(v) => onUpdateAttribute(id, "mappingName", v)}
            disabled={!flowMapping.options.length && !attr.mappingName}
          />
        </SegmentedGroup>
      ) : (
        <TextField
          aria-label={mappingLabel}
          value={attr.mappingName || ""}
          onChange={(e) => onUpdateAttribute(id, "mappingName", e.target.value)}
          placeholder={mappingNameHint}
          className={styles.mappingNameField}
          icon={<IconMapping />}
        />
      )}
      <ScriptInlineInput
        ariaLabel={t("attribute.modifierMapping")}
        className={formStyles.argValueInput}
        onScriptChange={(script) =>
          onUpdateAttribute(id, "mappingScript", script)
        }
        placeholder={mappingValueHint}
        title={mappingValueHint}
        script={attr.mappingScript || ""}
      />
    </>
  );

  return (
    <div ref={panelRef} className={styles.panel}>
      <SettingLine
        field="collect"
        label="stepEditor.collectSelect"
        isShown={canCollect(attr.role)}
      >
        <AttributeCollectControl
          collect={attr.collect}
          forEach={attr.forEach}
          onCollectChange={(collect) =>
            onUpdateAttribute(id, "collect", collect)
          }
          onForEachChange={(forEach) =>
            onUpdateAttribute(id, "forEach", forEach)
          }
        />
      </SettingLine>
      <SettingLine
        field="match"
        label="attribute.modifierMatch"
        isShown={isMatchableRole(attr.role)}
      >
        <ScriptInlineInput
          ariaLabel={t("attribute.modifierMatch")}
          className={formStyles.argValueInput}
          onScriptChange={(script) =>
            onUpdateAttribute(id, "matchScript", script)
          }
          placeholder={t("stepEditor.scriptHint", {
            hint: t("stepEditor.scriptValue.candidate"),
            example: t("stepEditor.matchScriptPlaceholder"),
          })}
          icon={<IconAttributeMatch />}
          script={attr.matchScript || ""}
          title={t("stepEditor.attributeMatchTitle")}
        />
      </SettingLine>
      <SettingLine
        field="default"
        label="stepEditor.settings.default"
        isShown={attr.role === "optional"}
      >
        <AttributeValueInput
          attr={attr}
          onUpdateAttribute={onUpdateAttribute}
        />
        <DurationInput
          ariaLabel={t("attribute.modifierDeadline")}
          showAllUnits
          value={attr.deadline || 0}
          onChange={(ms) => onUpdateAttribute(id, "deadline", ms || undefined)}
          className={styles.durationField}
        />
      </SettingLine>
      <SettingLine
        field="mapping"
        label="stepEditor.settings.mapTo"
        isShown={hasMapping && !isOutput}
      >
        {mappingControls}
      </SettingLine>
      <SettingLine
        field="mapping"
        label="stepEditor.settings.mapFrom"
        isShown={hasMapping && isOutput}
      >
        {mappingControls}
      </SettingLine>
      <SettingLine
        field="compensated"
        label="stepEditor.settings.compensate"
        isShown={shouldShowCompensation}
      >
        <SegmentedControl
          ariaLabel={`${t("stepEditor.compensatedAttributeLabel")} ${
            attr.name || id
          }`}
          disabled={hasCompensationConflict}
          title={
            hasCompensationConflict
              ? t("stepEditor.compensatedAttributeConflict", {
                  name: innerName,
                })
              : t("stepEditor.compensatedAttributeTitle")
          }
          value={attr.compensated ? "yes" : "no"}
          onChange={(v) => onCompensationChange(v === "yes")}
          options={[
            { value: "yes", label: t("stepEditor.compensated.yes") },
            { value: "no", label: t("stepEditor.compensated.no") },
          ]}
        />
      </SettingLine>
    </div>
  );
};

export default AttributeSettingsPanel;
