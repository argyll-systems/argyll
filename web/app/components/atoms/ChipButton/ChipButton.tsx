import React from "react";
import styles from "./ChipButton.module.css";

interface ChipButtonProps {
  children: string;
  icon?: React.ReactNode;
  truncate?: boolean;
  onClick: () => void;
}

const ChipButton: React.FC<ChipButtonProps> = ({
  children,
  icon,
  truncate,
  onClick,
}) => (
  <button
    type="button"
    className={truncate ? styles.truncated : styles.chip}
    onClick={onClick}
    title={children}
  >
    {icon && (
      <span aria-hidden="true" className={styles.icon}>
        {icon}
      </span>
    )}
    <span className={styles.text}>{children}</span>
  </button>
);

export default ChipButton;
