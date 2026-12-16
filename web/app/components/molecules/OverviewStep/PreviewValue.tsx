import React from "react";
import Tooltip from "@/app/components/atoms/Tooltip";
import TooltipSection from "@/app/components/atoms/TooltipSection";
import styles from "@/app/components/molecules/StepShared/StepAttributesSection.module.css";

interface PreviewValueProps {
  value: string;
  title: string;
  icon: React.ReactNode;
  isAbsent?: boolean;
}

const PreviewValue: React.FC<PreviewValueProps> = ({
  value,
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
      <TooltipSection title={title} icon={icon} monospace>
        {value}
      </TooltipSection>
    </Tooltip>
  </div>
);

export default PreviewValue;
