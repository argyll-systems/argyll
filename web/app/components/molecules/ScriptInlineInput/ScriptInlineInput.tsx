import React from "react";
import TextField from "@/app/components/molecules/TextField";
import SegmentedGroup from "@/app/components/molecules/SegmentedGroup";
import styles from "./ScriptInlineInput.module.css";

export interface ScriptInlineInputProps {
  ariaLabel?: string;
  className?: string;
  icon?: React.ReactNode;
  leading?: React.ReactNode;
  onScriptChange: (script: string) => void;
  placeholder: string;
  script: string;
  title?: string;
}

const ScriptInlineInput: React.FC<ScriptInlineInputProps> = ({
  ariaLabel,
  className,
  icon,
  leading,
  onScriptChange,
  placeholder,
  script,
  title,
}) => (
  <SegmentedGroup className={className}>
    {leading}
    <TextField
      aria-label={ariaLabel}
      className={styles.field}
      icon={icon}
      isSegment
      value={script}
      onChange={(e) => onScriptChange(e.target.value)}
      placeholder={placeholder}
      title={title}
    />
  </SegmentedGroup>
);

export default ScriptInlineInput;
