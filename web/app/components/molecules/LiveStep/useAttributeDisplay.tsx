import React, { useMemo } from "react";
import {
  IconAttributeStatusCompensated,
  IconAttributeStatusCompensateFailed,
  IconAttributeStatusBlocked,
  IconAttributeStatusDefaulted,
  IconAttributeStatusFailed,
  IconAttributeStatusFlowStart,
  IconAttributeStatusNotWinner,
  IconAttributeStatusOmitted,
  IconAttributeStatusPending,
  IconAttributeStatusSatisfied,
  IconAttributeStatusSkipped,
  IconAttributeStatusWinner,
} from "@/utils/iconRegistry";
import Tooltip from "@/app/components/atoms/Tooltip";
import TooltipSection from "@/app/components/atoms/TooltipSection";
import { useT } from "@/app/i18n";
import { ArgType, StatusBadgeContext } from "./attributeUtils";
import styles from "@/app/components/molecules/StepShared/StepAttributesSection.module.css";

interface StatusTooltipProps {
  status: string;
  Icon: React.ComponentType<React.SVGProps<SVGSVGElement>>;
  className: string;
}

const StatusTooltip: React.FC<StatusTooltipProps> = ({
  status,
  Icon,
  className,
}) => {
  const t = useT();
  const label = t(`liveStep.attributeStatus.${status}`);
  return (
    <Tooltip
      className={className}
      trigger={
        <Icon role="img" aria-label={label} className={styles.statusIcon} />
      }
    >
      <TooltipSection
        title={t("liveStep.attributeStatusTitle")}
        icon={<Icon />}
      >
        {label}
      </TooltipSection>
    </Tooltip>
  );
};

const badge = (
  statusClass: string,
  Icon: StatusTooltipProps["Icon"],
  status = statusClass
): React.ReactElement => (
  <StatusTooltip
    status={status}
    Icon={Icon}
    className={`${styles.argStatusBadge} ${styles[statusClass]} arg-status-badge ${statusClass === "notWinner" ? "not-winner" : statusClass}`}
  />
);

const pendingBadge = (): React.ReactElement =>
  badge("pending", IconAttributeStatusPending);

const progressBadge = (): React.ReactElement =>
  badge("progress", IconAttributeStatusPending);

const skippedBadge = (): React.ReactElement =>
  badge("skipped", IconAttributeStatusSkipped);

const failedBadge = (): React.ReactElement =>
  badge("failed", IconAttributeStatusFailed);

const noValueBadge = () =>
  badge("satisfied", IconAttributeStatusSatisfied, "none");

const optionalResolvedBadge = (
  context: StatusBadgeContext
): React.ReactElement => {
  if (context.wasDefaulted)
    return badge("defaulted", IconAttributeStatusDefaulted);
  if (context.isSatisfied)
    return badge("satisfied", IconAttributeStatusSatisfied);
  if (context.collectedNone) return noValueBadge();
  return badge("skipped", IconAttributeStatusOmitted, "omitted");
};

const optionalStatusBadge = (
  context: StatusBadgeContext
): React.ReactElement | null => {
  if (!context.executionStatus || context.executionStatus === "pending") {
    return context.isAvailable ? progressBadge() : pendingBadge();
  }
  if (context.isUnsatisfied) return failedBadge();
  if (context.executionStatus === "skipped" && !context.isSatisfied)
    return skippedBadge();
  return optionalResolvedBadge(context);
};

// The engine supplies these values, so nothing upstream is ever awaited
const flowStartStatusBadge = (
  context: StatusBadgeContext
): React.ReactElement | null =>
  context.executionStatus === "skipped"
    ? badge("skipped", IconAttributeStatusSkipped, "stepSkipped")
    : badge("flowStart", IconAttributeStatusFlowStart);

const requiredStatusBadge = (
  context: StatusBadgeContext
): React.ReactElement | null => {
  if (!context.executionStatus || context.executionStatus === "pending") {
    return context.isAvailable ? progressBadge() : pendingBadge();
  }
  if (context.isUnsatisfied) return failedBadge();
  if (context.collectedNone) return noValueBadge();
  if (context.isSatisfied)
    return badge("satisfied", IconAttributeStatusSatisfied);
  if (
    context.executionStatus === "failed" ||
    context.executionStatus === "skipped"
  )
    return failedBadge();
  if (context.isAvailable) return progressBadge();
  return pendingBadge();
};

const outputStatusBadge = (
  context: StatusBadgeContext
): React.ReactElement | null => {
  if (context.isWinner)
    return badge("satisfied", IconAttributeStatusWinner, "published");
  if (
    context.executionStatus === "skipped" ||
    context.executionStatus === "failed"
  )
    return badge("skipped", IconAttributeStatusBlocked, "blocked");
  if (context.executionStatus === "active") return pendingBadge();
  if (context.executionStatus === "completed")
    return badge("notWinner", IconAttributeStatusNotWinner);
  return (
    <div
      className={`${styles.argStatusBadge} ${styles.placeholder} arg-status-badge placeholder`}
    />
  );
};

export const useAttributeStatusBadge = () => {
  return useMemo(
    () =>
      (
        argType: ArgType,
        context: StatusBadgeContext
      ): React.ReactElement | null => {
        if (context.compensation) {
          const status = context.compensation;
          const Icon =
            status === "compensate_failed"
              ? IconAttributeStatusCompensateFailed
              : IconAttributeStatusCompensated;
          return badge(status, Icon);
        }
        switch (argType) {
          case "optional":
            return optionalStatusBadge(context);
          case "const":
          case "meta":
          case "feed":
            return flowStartStatusBadge(context);
          case "required":
            return requiredStatusBadge(context);
          case "output":
          case "metric":
            return outputStatusBadge(context);
          default:
            return null;
        }
      },
    []
  );
};
