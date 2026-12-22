import React from "react";
import type { Handling } from "@/app/api";
import AttributeNameControl from "@/app/components/molecules/AttributeNameControl";
import InlineSelectDropdown from "@/app/components/molecules/InlineSelectDropdown";
import SegmentedGroup from "@/app/components/molecules/SegmentedGroup";
import SchemaInfo from "@/app/components/molecules/StepShared/SchemaInfo";
import { useT } from "@/app/i18n";
import { IconExpandDown, IconExpandUp, IconRemove } from "@/utils/iconRegistry";
import styles from "./StepEditor.module.css";
import rowStyles from "./AttributeRow.module.css";
import formStyles from "./StepEditorForm.module.css";
import type {
  Attribute,
  FlowMappingOptions,
  UpdateAttribute,
} from "./stepEditorTypes";
import { canMap } from "./stepEditorConstants";
import AttributeChips from "./AttributeChips";
import AttributeSettingsPanel from "./AttributeSettingsPanel";
import AttributeValueControls from "./AttributeValueControls";
import { useAttributeRow } from "./useAttributeRow";

interface AttributeRowProps {
  attr: Attribute;
  flowMapping?: FlowMappingOptions;
  handling: Handling;
  compensatedInnerNames: Set<string>;
  nameSuggestions: readonly string[];
  onUpdateAttribute: UpdateAttribute;
  onRemoveAttribute: (id: string) => void;
  isExpanded: boolean;
  onExpandedChange: (isExpanded: boolean) => void;
}

const AttributeRow: React.FC<AttributeRowProps> = ({
  attr,
  flowMapping,
  handling,
  compensatedInnerNames,
  nameSuggestions,
  onUpdateAttribute,
  onRemoveAttribute,
  isExpanded,
  onExpandedChange,
}) => {
  const t = useT();
  const {
    isCompensable,
    panelRef,
    handleToggleExpanded,
    handleOpenSetting,
    hasSettings,
    shouldShowCompensation,
    innerName,
    hasCompensationConflict,
    roleOptions,
    RoleIcon,
    roleClassName,
  } = useAttributeRow({
    attr,
    handling,
    compensatedInnerNames,
    isExpanded,
    onExpandedChange,
  });

  const hasValueControl = !canMap(attr.role);
  const inputsRef = React.useRef<HTMLDivElement>(null);
  const handleCompensationChange = (isCompensated: boolean) => {
    if (!isCompensated && !isCompensable) {
      inputsRef.current?.querySelector("input")?.focus();
    }
    onUpdateAttribute(attr.id, "compensated", isCompensated);
  };
  const isPanelOpen = isExpanded && hasSettings;
  return (
    <div
      className={[rowStyles.attrRow, isPanelOpen && rowStyles.attrRowExpanded]
        .filter(Boolean)
        .join(" ")}
    >
      <div ref={inputsRef} className={formStyles.attrRowInputs}>
        <SegmentedGroup className={formStyles.iconDropdownGroup}>
          <InlineSelectDropdown
            ariaLabel={t("stepEditor.attrRoleSelect")}
            faceIcon={
              <RoleIcon className={`${styles.iconMd} ${roleClassName}`} />
            }
            onChange={(v) => onUpdateAttribute(attr.id, "role", v)}
            options={roleOptions}
            value={attr.role}
          />
        </SegmentedGroup>
        <AttributeNameControl
          name={attr.name}
          className={rowStyles.name}
          suggestions={nameSuggestions}
          nameAdornment={
            <SchemaInfo
              name={attr.name}
              className={rowStyles.schemaInfoIcon}
              iconClassName={styles.controlIcon}
            />
          }
          onNameChange={(name) => onUpdateAttribute(attr.id, "name", name)}
        />
        {hasValueControl && (
          <AttributeValueControls
            attr={attr}
            onUpdateAttribute={onUpdateAttribute}
          />
        )}
        <AttributeChips attr={attr} onOpen={handleOpenSetting} />
        <div className={rowStyles.actions}>
          {hasSettings && (
            <button
              type="button"
              onClick={handleToggleExpanded}
              className={rowStyles.settings}
              title={t("stepEditor.attributeSettingsLabel")}
              aria-expanded={isExpanded}
              aria-label={`${t("stepEditor.attributeSettingsLabel")} ${
                attr.name || attr.id
              }`}
            >
              {isExpanded ? (
                <IconExpandUp className={styles.iconSm} />
              ) : (
                <IconExpandDown className={styles.iconSm} />
              )}
            </button>
          )}
          <button
            type="button"
            onClick={() => onRemoveAttribute(attr.id)}
            className={formStyles.removeButtonStyle}
            title={t("stepEditor.removeAttribute")}
          >
            <IconRemove className={styles.iconSm} />
          </button>
        </div>
      </div>
      {isPanelOpen && (
        <AttributeSettingsPanel
          attr={attr}
          panelRef={panelRef}
          shouldShowCompensation={shouldShowCompensation}
          onCompensationChange={handleCompensationChange}
          hasCompensationConflict={hasCompensationConflict}
          innerName={innerName}
          flowMapping={flowMapping}
          onUpdateAttribute={onUpdateAttribute}
        />
      )}
      {attr.validationError && (
        <div className={rowStyles.validationError}>{attr.validationError}</div>
      )}
    </div>
  );
};

export default AttributeRow;
