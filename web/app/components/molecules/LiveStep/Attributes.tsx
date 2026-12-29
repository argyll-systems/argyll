import React from "react";
import { Step, ExecutionResult } from "@/app/api";
import CodePreview from "@/app/components/atoms/CodePreview";
import StepSection from "@/app/components/atoms/StepSection";
import Tooltip from "@/app/components/atoms/Tooltip";
import type { CompensationStatus } from "@/app/hooks/useStepProgress";
import { useT } from "@/app/i18n";
import { isValidTimestamp } from "@/utils/dates";
import { getArgIcon } from "@/utils/iconRegistry";
import { formatCompactJSON, formatJSON } from "@/utils/jsonUtils";
import {
  getSortedAttributes,
  getSpecPreview,
  ROLE_ARG_TYPE,
} from "@/utils/stepUtils";
import {
  getAttributeTooltipTitle,
  getAttributeValue,
  UnifiedArg,
} from "./attributeUtils";
import { useAttributeStatusBadge } from "./useAttributeDisplay";
import ArgName from "@/app/components/molecules/StepShared/ArgName";
import styles from "@/app/components/molecules/StepShared/StepAttributesSection.module.css";

interface AttributesProps {
  step: Step;
  satisfiedArgs: Set<string>;
  availableArgs?: Set<string>;
  defaultedArgs?: ReadonlySet<string>;
  execution?: ExecutionResult;
  compensationByAttribute?: ReadonlyMap<string, CompensationStatus>;
  attributeProvenance?: ReadonlyMap<string, ReadonlySet<string>>;
}

interface AttributeItemProps {
  arg: UnifiedArg;
  isWinner: boolean;
  wasDefaulted: boolean;
  execution?: ExecutionResult;
  compensation?: CompensationStatus;
  satisfiedArgs: Set<string>;
  availableArgs: Set<string>;
}

const AttributeItem: React.FC<AttributeItemProps> = ({
  arg,
  isWinner,
  wasDefaulted,
  execution,
  compensation,
  satisfiedArgs,
  availableArgs,
}) => {
  const t = useT();
  const renderStatusBadge = useAttributeStatusBadge();

  const { hasValue, value } = getAttributeValue(arg, execution);
  const preview = hasValue
    ? formatCompactJSON(value)
    : getSpecPreview(arg.spec);
  const isConst = arg.argType === "const";
  const isUnsatisfied = execution?.unsatisfied?.includes(arg.name) ?? false;
  const hasExecutionDecision = !!execution && execution.status !== "pending";
  const { collect } = arg.spec.required ?? arg.spec.optional ?? {};
  const isSatisfied =
    hasExecutionDecision && (isConst ? hasValue : satisfiedArgs.has(arg.name));
  const isAvailable =
    !hasExecutionDecision && !isSatisfied && availableArgs.has(arg.name);

  const { Icon, className } = getArgIcon(arg.argType);

  const statusBadge = renderStatusBadge(arg.argType, {
    compensation,
    isSatisfied,
    isAvailable,
    executionStatus: execution?.status,
    isUnsatisfied,
    collectedNone:
      collect === "none" && isValidTimestamp(execution?.started_at),
    isWinner,
    wasDefaulted,
  });

  const argItem = (
    <div
      className={styles.argItem}
      data-arg-type={arg.argType}
      data-arg-name={arg.name}
    >
      <ArgName name={arg.name} spec={arg.spec} />
      <div className={styles.argTypeContainer}>
        {preview && <span className={styles.argPreview}>{preview}</span>}
        {statusBadge}
      </div>
    </div>
  );

  const key = `${arg.argType}-${arg.name}`;
  return hasValue ? (
    <Tooltip key={key} trigger={argItem}>
      <CodePreview
        title={t(getAttributeTooltipTitle(arg.argType, wasDefaulted))}
        icon={<Icon className={className} />}
        code={formatJSON(value)}
      />
    </Tooltip>
  ) : (
    <div key={key}>{argItem}</div>
  );
};

const Attributes: React.FC<AttributesProps> = ({
  step,
  satisfiedArgs,
  availableArgs = new Set(),
  defaultedArgs,
  execution,
  compensationByAttribute,
  attributeProvenance,
}) => {
  const unifiedArgs: UnifiedArg[] = getSortedAttributes(
    step.attributes || {}
  ).map(({ name, spec }) => ({
    name,
    argType: ROLE_ARG_TYPE[spec.role],
    spec,
  }));

  if (unifiedArgs.length === 0) {
    return null;
  }

  return (
    <StepSection className="step-args-section" data-testid="step-args">
      {unifiedArgs.map((arg) => (
        <AttributeItem
          key={`${arg.argType}-${arg.name}`}
          arg={arg}
          isWinner={attributeProvenance?.get(arg.name)?.has(step.id) ?? false}
          wasDefaulted={defaultedArgs?.has(arg.name) ?? false}
          execution={execution}
          compensation={compensationByAttribute?.get(arg.name)}
          satisfiedArgs={satisfiedArgs}
          availableArgs={availableArgs}
        />
      ))}
    </StepSection>
  );
};

export default React.memo(Attributes);
