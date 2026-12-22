import React from "react";
import TextField from "@/app/components/molecules/TextField";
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
    <TextField
      aria-label={ariaLabel}
      className={[styles.durationInput, className].filter(Boolean).join(" ")}
      icon={<IconDuration />}
      isInvalid={!isValid}
      value={inputValue}
      onChange={handlers.onChange}
      onFocus={handlers.onFocus}
      onBlur={handlers.onBlur}
      placeholder={placeholder ?? t("durationInput.placeholder")}
      title={t("durationInput.title")}
    />
  );
};

export default DurationInput;
