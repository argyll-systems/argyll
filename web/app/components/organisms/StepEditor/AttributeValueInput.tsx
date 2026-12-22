import React from "react";
import TextField from "@/app/components/molecules/TextField";
import { useT } from "@/app/i18n";
import { IconAttributeStatusDefaulted } from "@/utils/iconRegistry";
import type { Attribute, UpdateAttribute } from "./stepEditorTypes";
import styles from "./StepEditorForm.module.css";

interface AttributeValueInputProps {
  attr: Attribute;
  onUpdateAttribute: UpdateAttribute;
}

const AttributeValueInput: React.FC<AttributeValueInputProps> = ({
  attr,
  onUpdateAttribute,
}) => {
  const t = useT();
  const isConst = attr.role === "const";
  const label = t(
    isConst ? "liveStep.constValue" : "stepEditor.settings.default"
  );

  return (
    <TextField
      aria-label={label}
      value={attr.defaultValue ?? ""}
      onChange={(e) =>
        onUpdateAttribute(attr.id, "defaultValue", e.target.value)
      }
      placeholder={
        isConst ? label : t("stepEditor.attributeDefaultPlaceholder")
      }
      className={styles.argValueInput}
      icon={isConst ? undefined : <IconAttributeStatusDefaulted />}
      title={isConst ? label : t("stepEditor.attributeDefaultTitle")}
    />
  );
};

export default AttributeValueInput;
