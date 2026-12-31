import React from "react";
import { Step } from "@/app/api";
import StepHeader from "@/app/components/molecules/StepHeader";
import Attributes from "@/app/components/molecules/OverviewStep/Attributes";
import StepPredicate from "@/app/components/molecules/StepPredicate";
import Footer from "@/app/components/molecules/OverviewStep/Footer";
import { useT } from "@/app/i18n";
import pulseStyles from "@/app/styles/components/pulse.module.css";
import { useWidget } from "./useWidget";

interface WidgetProps {
  step: Step;
  isSelected?: boolean;
  onClick?: (e: React.MouseEvent<HTMLDivElement>) => void;
  mode?: "list" | "diagram";
  style?: React.CSSProperties;
  className?: string;
  isInPreviewPlan?: boolean;
  isPreviewMode?: boolean;
  linkedAttributes?: Set<string>;
  diagramContainerRef?: React.RefObject<HTMLDivElement | null>;
}

const Widget: React.FC<WidgetProps> = ({
  step,
  isSelected = false,
  onClick,
  mode = "list",
  style,
  className = "",
  isInPreviewPlan = true,
  isPreviewMode = false,
  linkedAttributes,
  diagramContainerRef,
}) => {
  const t = useT();
  const {
    healthStatus,
    healthError,
    healthNodes,
    stepType,
    isHighlighted,
    isGrayedOut,
    isEditable,
    focusedAttributeName,
    init,
    missingInit,
    handleHoverAttribute,
    handleDoubleClick,
  } = useWidget({ step, isInPreviewPlan, isPreviewMode, diagramContainerRef });

  const widgetClassName = [
    "step-widget",
    stepType,
    mode,
    isSelected && "selected",
    onClick && "clickable",
    isHighlighted && pulseStyles.pulse,
    isGrayedOut && "grayed-out",
    className,
  ]
    .filter(Boolean)
    .join(" ");

  return (
    <>
      <div
        className={widgetClassName}
        style={style}
        onClick={onClick}
        onDoubleClick={handleDoubleClick}
        title={isEditable ? t("overviewStep.doubleClickEdit") : undefined}
      >
        <StepHeader step={step} />
        <Attributes
          step={step}
          focusedAttributeName={focusedAttributeName}
          init={init}
          missingInit={missingInit}
          linkedAttributes={linkedAttributes}
          onHoverAttribute={handleHoverAttribute}
        />
        <StepPredicate step={step} />
        <Footer
          step={step}
          healthStatus={healthStatus}
          healthError={healthError}
          healthNodes={healthNodes}
        />
      </div>
    </>
  );
};

export default React.memo(Widget);
