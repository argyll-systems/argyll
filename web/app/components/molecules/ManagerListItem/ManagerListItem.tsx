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

const scrollToFirst = (row: HTMLButtonElement | null) => {
  const first = row?.parentElement?.querySelector("[data-highlighted]");
  if (first === row) row?.scrollIntoView({ block: "nearest" });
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
    ref={isHighlighted ? scrollToFirst : undefined}
    type="button"
    data-highlighted={isHighlighted || undefined}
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
