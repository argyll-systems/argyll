import { useEffect } from "react";

const VIEW_CONTROLS = ".react-flow__panel";

const isViewControl = ({ target }: Event) =>
  (target as Element).closest(VIEW_CONTROLS) !== null;

export const useCancelHighlight = (isActive: boolean, onCancel: () => void) => {
  useEffect(() => {
    if (!isActive) return;

    const handleAction = (e: Event) => {
      if (!isViewControl(e)) onCancel();
    };
    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape") onCancel();
      if (e.key === "Enter") handleAction(e);
    };

    document.addEventListener("click", handleAction, true);
    document.addEventListener("keydown", handleKeyDown, true);
    return () => {
      document.removeEventListener("click", handleAction, true);
      document.removeEventListener("keydown", handleKeyDown, true);
    };
  }, [isActive, onCancel]);
};
