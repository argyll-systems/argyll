import React from "react";
import type { Handling } from "@/app/api";
import type { InlineSelectOption } from "@/app/components/molecules/InlineSelectDropdown";
import { useT } from "@/app/i18n";
import { getArgIcon } from "@/utils/iconRegistry";
import styles from "./StepEditor.module.css";
import type { Attribute, AttributeSettingField } from "./stepEditorTypes";
import {
  ATTRIBUTE_ROLE_TYPES,
  canMap,
  getInnerName,
  isMatchableRole,
} from "./stepEditorConstants";

interface AttributeRowOptions {
  attr: Attribute;
  handling: Handling;
  compensatedInnerNames: Set<string>;
  isExpanded: boolean;
  onExpandedChange: (isExpanded: boolean) => void;
}

export const useAttributeRow = ({
  attr,
  handling,
  compensatedInnerNames,
  isExpanded,
  onExpandedChange,
}: AttributeRowOptions) => {
  const t = useT();
  const panelRef = React.useRef<HTMLDivElement>(null);
  const [focusField, setFocusField] =
    React.useState<AttributeSettingField | null>(null);
  const handleToggleExpanded = () => onExpandedChange(!isExpanded);
  const handleOpenSetting = (field: AttributeSettingField) => {
    onExpandedChange(true);
    setFocusField(field);
  };

  React.useEffect(() => {
    if (!focusField) return;
    const line = panelRef.current?.querySelector(
      `[data-field="${focusField}"]`
    );
    const focusDeadline =
      focusField === "default" && !attr.defaultValue?.trim();
    const focusScript = focusField === "mapping" && !attr.mappingName?.trim();
    const inputs = line?.querySelectorAll("input");
    if (inputs?.length && (focusDeadline || focusScript)) {
      inputs[inputs.length - 1].focus();
    } else {
      const selector =
        focusField === "match" ? "input" : "input, button:enabled";
      line?.querySelector<HTMLElement>(selector)?.focus();
    }
    setFocusField(null);
  }, [focusField, isExpanded, attr.defaultValue, attr.mappingName]);

  const isCompensable = handling === "compensated" && attr.role !== "metric";
  const innerName = getInnerName(attr);
  const hasCompensationConflict =
    !attr.compensated && compensatedInnerNames.has(innerName);
  // a set flag stays editable where it is invalid, so it can be cleared
  const shouldShowCompensation = isCompensable || Boolean(attr.compensated);
  const hasSettings =
    isMatchableRole(attr.role) || canMap(attr.role) || shouldShowCompensation;
  React.useEffect(() => {
    if (isExpanded && !hasSettings) onExpandedChange(false);
  }, [isExpanded, hasSettings, onExpandedChange]);

  const roleOptions: InlineSelectOption[] = ATTRIBUTE_ROLE_TYPES.map((type) => {
    const { Icon, className } = getArgIcon(type);
    return {
      value: type,
      label: t(`stepEditor.attrRole.${type}`),
      icon: <Icon className={`${styles.controlIcon} ${className}`} />,
    };
  });

  const { Icon: RoleIcon, className: roleClassName } = getArgIcon(attr.role);

  return {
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
  };
};
