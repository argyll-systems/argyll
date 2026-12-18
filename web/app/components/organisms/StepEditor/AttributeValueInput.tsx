import React from "react";
import { useT } from "@/app/i18n";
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
    <input
      type="text"
      aria-label={label}
      value={attr.defaultValue ?? ""}
      onChange={(e) =>
        onUpdateAttribute(attr.id, "defaultValue", e.target.value)
      }
      placeholder={
        isConst ? label : t("stepEditor.attributeDefaultPlaceholder")
      }
      className={`${styles.argInput} ${styles.argValueInput}`}
      title={isConst ? label : t("stepEditor.attributeDefaultTitle")}
    />
  );
};

export default AttributeValueInput;
