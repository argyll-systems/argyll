import React from "react";
import { Step, ExecutionResult } from "@/app/api";
import CodePreview from "@/app/components/atoms/CodePreview";
import StepSection from "@/app/components/atoms/StepSection";
import Tooltip from "@/app/components/atoms/Tooltip";
import { useT } from "@/app/i18n";
import { getArgIcon } from "@/utils/iconRegistry";
import { valuesEqual } from "@/utils/inputFormatUtils";
import { parseInputValue } from "@/utils/inputParseUtils";
import { formatCompactJSON, formatJSON } from "@/utils/jsonUtils";
import {
  getAttributeModifiers,
  getSortedAttributes,
  getSpecPreview,
  ROLE_ARG_TYPE,
} from "@/utils/stepUtils";
import {
  getExecutionInputName,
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
  execution?: ExecutionResult;
  // attribute name -> step ID that produced it
  attributeProvenance?: Map<string, string>;
}

interface AttributeItemProps {
  arg: UnifiedArg;
  stepId: string;
  execution?: ExecutionResult;
  attributeProvenance: Map<string, string>;
  satisfiedArgs: Set<string>;
  availableArgs: Set<string>;
}

const defaultMatchesExecutionInput = (
  rawDefault: unknown,
  executionValue: unknown
): boolean => {
  if (typeof rawDefault !== "string") return false;
  return valuesEqual(parseInputValue(rawDefault), executionValue);
};

const AttributeItem: React.FC<AttributeItemProps> = ({
  arg,
  stepId,
  execution,
  attributeProvenance,
  satisfiedArgs,
  availableArgs,
}) => {
  const t = useT();
  const renderStatusBadge = useAttributeStatusBadge();

  const { hasValue, value } = getAttributeValue(arg, execution);
  const preview = hasValue
    ? formatCompactJSON(value)
    : getSpecPreview(arg.spec);
  const isWinner = attributeProvenance.get(arg.name) === stepId;
  const isConst = arg.argType === "const";
  const isUnsatisfied = execution?.unsatisfied?.includes(arg.name) ?? false;
  const hasExecutionDecision = !!execution && execution.status !== "pending";
  const executionInputName = getExecutionInputName(arg);
  const executionInputValue = execution?.inputs?.[executionInputName];
  const isOptionalArg = arg.argType === "optional";
  const hasExecutionInput =
    !!execution?.inputs && executionInputName in execution.inputs;
  const optionalUsedDefault =
    hasExecutionDecision &&
    isOptionalArg &&
    hasExecutionInput &&
    defaultMatchesExecutionInput(
      arg.spec.optional?.default,
      executionInputValue
    );
  const isSatisfied =
    hasExecutionDecision &&
    (isConst || optionalUsedDefault ? hasValue : satisfiedArgs.has(arg.name));
  const isAvailable =
    !hasExecutionDecision && !isSatisfied && availableArgs.has(arg.name);

  const { Icon, className } = getArgIcon(arg.argType);

  const isProvidedByUpstream = isOptionalArg
    ? hasExecutionDecision && hasExecutionInput && !optionalUsedDefault
    : undefined;
  const wasDefaulted = isOptionalArg
    ? optionalUsedDefault
    : isConst
      ? hasValue
      : undefined;

  const statusBadge = renderStatusBadge(arg.argType, {
    isSatisfied,
    isAvailable,
    executionStatus: execution?.status,
    isUnsatisfied,
    isWinner,
    isProvidedByUpstream,
    wasDefaulted,
  });

  const argItem = (
    <div
      className={styles.argItem}
      data-arg-type={arg.argType}
      data-arg-name={arg.name}
    >
      <ArgName
        name={arg.name}
        argType={arg.argType}
        modifiers={arg.modifiers}
      />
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
  execution,
  attributeProvenance = new Map(),
}) => {
  const unifiedArgs: UnifiedArg[] = getSortedAttributes(
    step.attributes || {}
  ).map(({ name, spec }) => ({
    name,
    argType: ROLE_ARG_TYPE[spec.role],
    spec,
    modifiers: getAttributeModifiers(spec),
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
          stepId={step.id}
          execution={execution}
          attributeProvenance={attributeProvenance}
          satisfiedArgs={satisfiedArgs}
          availableArgs={availableArgs}
        />
      ))}
    </StepSection>
  );
};

export default React.memo(Attributes);
