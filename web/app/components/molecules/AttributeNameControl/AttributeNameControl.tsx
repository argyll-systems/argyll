import React from "react";
import ComboInput from "@/app/components/molecules/ComboInput";
import SegmentedGroup from "@/app/components/molecules/SegmentedGroup";
import { useT } from "@/app/i18n";
import styles from "./AttributeNameControl.module.css";

interface AttributeNameControlProps {
  name: string;
  className: string;
  suggestions: readonly string[];
  nameAdornment?: React.ReactNode;
  onNameChange: (name: string) => void;
}

const AttributeNameControl: React.FC<AttributeNameControlProps> = ({
  name,
  className,
  suggestions,
  nameAdornment,
  onNameChange,
}) => {
  const t = useT();

  return (
    <SegmentedGroup className={className}>
      <ComboInput
        adornment={nameAdornment}
        ariaLabel={t("stepEditor.attributeNamePlaceholder")}
        className={styles.nameCombo}
        isSegment
        onChange={onNameChange}
        placeholder={t("stepEditor.attributeNamePlaceholder")}
        suggestions={suggestions}
        value={name}
      />
    </SegmentedGroup>
  );
};

export default AttributeNameControl;
