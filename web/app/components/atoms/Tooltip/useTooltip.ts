import React, { useEffect, useLayoutEffect, useRef, useState } from "react";
import { UI } from "@/constants/common";
import { HIDE_TOOLTIPS_EVENT } from "@/utils/tooltips";

export const useTooltip = (children: React.ReactNode) => {
  const [isVisible, setIsVisible] = useState(false);
  const [tooltipPosition, setTooltipPosition] = useState({
    top: 0,
    left: 0,
    alignRight: false,
  });
  const [isBelow, setIsBelow] = useState(false);
  const [portalRoot, setPortalRoot] = useState<Element>(document.body);
  const containerRef = useRef<HTMLDivElement>(null);
  const tooltipRef = useRef<HTMLDivElement>(null);

  const handleMouseOver = (e: React.MouseEvent) => {
    const container = containerRef.current;
    if (!container || !container.contains(e.target as Node)) return;
    if ((e.target as Element).closest("[data-tooltip]") !== container) {
      setIsVisible(false);
      return;
    }
    if (isVisible) return;
    // A modal dialog sits in the top layer, above anything portalled to body
    setPortalRoot(container.closest("dialog") ?? document.body);
    setIsVisible(true);
  };

  useLayoutEffect(() => {
    const container = containerRef.current;
    const tooltip = tooltipRef.current;
    if (!isVisible || !container || !tooltip) return;

    const rect = container.getBoundingClientRect();
    const { width, height } = tooltip.getBoundingClientRect();
    const viewportWidth =
      document.documentElement.clientWidth || window.innerWidth;
    const maxLeft = Math.max(0, viewportWidth - width);
    const alignRight = rect.left > maxLeft;
    const left = alignRight ? rect.right - width : rect.left;
    const spaceBelow = window.innerHeight - rect.bottom;
    const shouldShowBelow = spaceBelow >= height + UI.TOOLTIP_OFFSET;

    setIsBelow(shouldShowBelow);
    setTooltipPosition({
      top: shouldShowBelow
        ? rect.bottom + UI.TOOLTIP_OFFSET
        : rect.top - UI.TOOLTIP_OFFSET,
      left: Math.max(0, Math.min(left, maxLeft)),
      alignRight,
    });
  }, [children, isVisible, portalRoot]);

  const handleMouseLeave = () => {
    setIsVisible(false);
  };

  useEffect(() => {
    if (!isVisible) return;
    const handleHideTooltips = () => {
      setIsVisible(false);
    };

    document.addEventListener(HIDE_TOOLTIPS_EVENT, handleHideTooltips);
    return () => {
      document.removeEventListener(HIDE_TOOLTIPS_EVENT, handleHideTooltips);
    };
  }, [isVisible]);

  return {
    isVisible,
    tooltipPosition,
    isBelow,
    portalRoot,
    containerRef,
    tooltipRef,
    handleMouseOver,
    handleMouseLeave,
  };
};
