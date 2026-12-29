import React from "react";
import { createPortal } from "react-dom";
import styles from "./Tooltip.module.css";
import { useTooltip } from "./useTooltip";

interface TooltipProps {
  trigger: React.ReactNode;
  children: React.ReactNode;
  className?: string;
}

const Tooltip: React.FC<TooltipProps> = ({ trigger, children, className }) => {
  const {
    isVisible,
    tooltipPosition,
    isBelow,
    portalRoot,
    containerRef,
    tooltipRef,
    handleMouseOver,
    handleMouseLeave,
  } = useTooltip(children);

  const tooltip = (
    <div
      ref={tooltipRef}
      className={[
        styles.portal,
        tooltipPosition.alignRight && styles.alignRight,
        isBelow ? styles.below : styles.above,
      ]
        .filter(Boolean)
        .join(" ")}
      style={{
        position: "fixed",
        top: tooltipPosition.top,
        left: tooltipPosition.left,
        transform: isBelow ? "translateY(0)" : "translateY(-100%)",
      }}
    >
      {children}
    </div>
  );

  return (
    <>
      <div
        ref={containerRef}
        className={[styles.container, className].filter(Boolean).join(" ")}
        title=""
        data-tooltip
        onMouseOver={handleMouseOver}
        onMouseLeave={handleMouseLeave}
      >
        {trigger}
      </div>
      {isVisible && createPortal(tooltip, portalRoot)}
    </>
  );
};

export default Tooltip;
