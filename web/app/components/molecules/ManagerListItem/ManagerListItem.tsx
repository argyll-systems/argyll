import React from "react";
import styles from "./ManagerListItem.module.css";

export interface ManagerListItemProps {
  name: string;
  id?: string;
  description?: React.ReactNode;
  onClick: () => void;
  className?: string;
  isHighlighted?: boolean;
  children?: React.ReactNode;
}

const markAutofocus = (row: HTMLButtonElement | null) => {
  if (row) row.autofocus = true;
};

const ManagerListItem: React.FC<ManagerListItemProps> = ({
  name,
  id,
  description,
  onClick,
  className = "",
  isHighlighted = false,
  children,
}) => (
  <button
    ref={isHighlighted ? markAutofocus : undefined}
    type="button"
    data-arrow-focus-item="true"
    className={[styles.item, isHighlighted && styles.highlighted, className]
      .filter(Boolean)
      .join(" ")}
    onClick={onClick}
  >
    <span className={styles.label}>
      <span>
        <span className={styles.name}>{name}</span>
        {id && (
          <>
            {" "}
            <span className={styles.muted}>({id})</span>
          </>
        )}
      </span>
      <span className={styles.muted}>{description || " "}</span>
    </span>
    {children}
  </button>
);

export default ManagerListItem;
