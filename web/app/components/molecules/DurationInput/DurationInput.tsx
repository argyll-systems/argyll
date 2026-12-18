import React from "react";
import { IconDuration } from "@/utils/iconRegistry";
import { useDurationInput } from "./useDurationInput";
import styles from "./DurationInput.module.css";
import { useT } from "@/app/i18n";

interface DurationInputProps {
  ariaLabel?: string;
  value: number; // milliseconds
  onChange: (milliseconds: number) => void;
  className?: string;
  placeholderMs?: number;
  showAllUnits?: boolean;
}

const DurationInput: React.FC<DurationInputProps> = ({
  ariaLabel,
  value,
  onChange,
  className,
  placeholderMs,
  showAllUnits,
}) => {
  const t = useT();
  const { inputValue, isValid, placeholder, handlers } = useDurationInput(
    value,
    onChange,
    placeholderMs,
    showAllUnits
  );

  return (
    <div className={`${styles.durationInput} ${className || ""}`}>
      <IconDuration className={styles.icon} />
      <input
        aria-label={ariaLabel}
        type="text"
        value={inputValue}
        onChange={handlers.onChange}
        onFocus={handlers.onFocus}
        onBlur={handlers.onBlur}
        className={`${styles.input} ${!isValid ? styles.invalid : ""}`}
        placeholder={placeholder ?? t("durationInput.placeholder")}
        title={t("durationInput.title")}
      />
    </div>
  );
};

export default DurationInput;
