import React from "react";
import SegmentedGroup from "@/app/components/molecules/SegmentedGroup";
import styles from "./ScriptInlineInput.module.css";

export interface ScriptInlineInputProps {
  ariaLabel?: string;
  className?: string;
  leading?: React.ReactNode;
  onScriptChange: (script: string) => void;
  placeholder: string;
  placeholderIcon?: React.ReactNode;
  script: string;
  title?: string;
}

const ScriptInlineInput: React.FC<ScriptInlineInputProps> = ({
  ariaLabel,
  className,
  leading,
  onScriptChange,
  placeholder,
  placeholderIcon,
  script,
  title,
}) => (
  <SegmentedGroup className={className}>
    {leading}
    <span className={styles.inputWrapper}>
      {!script && placeholderIcon && (
        <span className={styles.placeholderIcon}>{placeholderIcon}</span>
      )}
      <input
        aria-label={ariaLabel}
        type="text"
        value={script}
        onChange={(e) => onScriptChange(e.target.value)}
        placeholder={placeholder}
        className={styles.input}
        title={title}
      />
    </span>
  </SegmentedGroup>
);

export default ScriptInlineInput;
