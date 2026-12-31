import React from "react";
import styles from "@/app/styles/components/manager.module.css";
import {
  findFocusItems,
  focusItem,
  handleArrowFocus,
} from "@/utils/arrowFocus";

export interface ManagerListProps {
  count: number;
  emptyLabel: string;
  isHidden: boolean;
  children: React.ReactNode;
}

const ManagerList: React.FC<ManagerListProps> = ({
  count,
  emptyLabel,
  isHidden,
  children,
}) => {
  const listRef = React.useRef<HTMLDivElement>(null);
  const focusedIdxRef = React.useRef(0);

  const handleFocus = (e: React.FocusEvent<HTMLDivElement>) => {
    focusedIdxRef.current = findFocusItems(e.currentTarget).indexOf(e.target);
  };

  React.useEffect(() => {
    const list = listRef.current;
    if (!list || document.activeElement !== document.body) return;
    const items = findFocusItems(list);
    focusItem(items[Math.min(focusedIdxRef.current, items.length - 1)]);
  }, [isHidden, count]);

  if (isHidden) return null;

  return (
    <div
      ref={listRef}
      className={styles.list}
      onFocus={handleFocus}
      onKeyDown={handleArrowFocus}
    >
      {count === 0 ? (
        <div className={styles.empty}>{emptyLabel}</div>
      ) : (
        children
      )}
    </div>
  );
};

export default ManagerList;
