import React from "react";
import styles from "./SegmentedControl.module.css";

export interface SegmentedControlOption {
  value: string;
  label: React.ReactNode;
}

interface SegmentedControlProps {
  options: SegmentedControlOption[];
  value: string;
  onChange: (value: string) => void;
  ariaLabel?: string;
  disabled?: boolean;
  title?: string;
}

const SegmentedControl: React.FC<SegmentedControlProps> = ({
  options,
  value,
  onChange,
  ariaLabel,
  disabled,
  title,
}) => (
  <div
    className={styles.track}
    role="group"
    aria-label={ariaLabel}
    title={title}
  >
    {options.map((opt) => (
      <button
        key={opt.value}
        type="button"
        className={[styles.segment, value === opt.value && styles.segmentActive]
          .filter(Boolean)
          .join(" ")}
        aria-pressed={value === opt.value}
        disabled={disabled}
        onClick={() => onChange(opt.value)}
      >
        {opt.label}
      </button>
    ))}
  </div>
);

export default SegmentedControl;
