import React from "react";
import styles from "./ChipButton.module.css";

interface ChipButtonProps {
  children: string;
  icon?: React.ReactNode;
  onClick: () => void;
}

const ChipButton: React.FC<ChipButtonProps> = ({ children, icon, onClick }) => (
  <button
    type="button"
    className={styles.chip}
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
