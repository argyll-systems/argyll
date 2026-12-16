import React from "react";
import CodePreview from "@/app/components/atoms/CodePreview";
import Tooltip from "@/app/components/atoms/Tooltip";
import styles from "@/app/components/molecules/StepShared/StepAttributesSection.module.css";

interface AttributeValuePreviewProps {
  value: string;
  code: string;
  title: string;
  icon: React.ReactNode;
  isAbsent?: boolean;
}

const AttributeValuePreview: React.FC<AttributeValuePreviewProps> = ({
  value,
  code,
  title,
  icon,
  isAbsent = false,
}) => (
  <div className={styles.argPreviewSlot}>
    <Tooltip
      className={styles.argPreviewTooltip}
      trigger={
        <span
          className={`${styles.argPreview} ${
            isAbsent ? styles.argPreviewAbsent : ""
          }`}
        >
          {value}
        </span>
      }
    >
      <CodePreview title={title} icon={icon} code={code} />
    </Tooltip>
  </div>
);

export default AttributeValuePreview;
