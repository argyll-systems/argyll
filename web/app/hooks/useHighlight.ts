import { useCallback, useEffect, useState } from "react";
import { isTextField } from "@/utils/domUtils";

const VIEW_CONTROLS = ".react-flow__panel";
const CANCEL_KEYS = new Set([
  "ArrowUp",
  "ArrowDown",
  "ArrowLeft",
  "ArrowRight",
  "Home",
  "End",
  "PageUp",
  "PageDown",
  "/",
  "?",
]);

const isViewControl = ({ target }: Event) =>
  (target as Element).closest(VIEW_CONTROLS) !== null;

const isCancelKey = (e: KeyboardEvent) => {
  if (e.key === "Escape") return true;
  if (e.key === "Enter") return !isViewControl(e);
  return CANCEL_KEYS.has(e.key) && !isTextField(e.target as Element);
};

export const useHighlight = () => {
  const [highlightedIds, setHighlightedIds] = useState<string[]>([]);
  const cancelHighlight = useCallback(() => setHighlightedIds([]), []);
  const isActive = highlightedIds.length > 0;

  useEffect(() => {
    if (!isActive) return;

    const handleClick = (e: MouseEvent) => {
      if (!isViewControl(e)) cancelHighlight();
    };
    const handleKeyDown = (e: KeyboardEvent) => {
      if (isCancelKey(e)) cancelHighlight();
    };

    document.addEventListener("click", handleClick, true);
    document.addEventListener("keydown", handleKeyDown, true);
    return () => {
      document.removeEventListener("click", handleClick, true);
      document.removeEventListener("keydown", handleKeyDown, true);
    };
  }, [isActive, cancelHighlight]);

  return { highlightedIds, setHighlightedIds, cancelHighlight };
};
