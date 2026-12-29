import { useMemo } from "react";
import type { CompensationStatus } from "@/app/hooks/useStepProgress";
import {
  AttributeRole,
  Step,
  FlowContext,
  ExecutionResult,
  isProducerRole,
} from "@/app/api";
import { getInputName } from "@/app/components/molecules/LiveStep/attributeUtils";

export interface NodeDataResult {
  execution: ExecutionResult | undefined;
  resolved: Set<string>;
  satisfied: Set<string>;
  defaulted: Set<string>;
  compensationByAttribute: Map<string, CompensationStatus>;
}

export interface FlowExecutionData {
  flowData?: FlowContext | null;
  provenance?: ReadonlyMap<string, ReadonlySet<string>>;
  execution?: ExecutionResult;
  compensationByStep?: ReadonlyMap<string, CompensationStatus>;
  resolvedAttributes?: string[];
}

const sourceCompensation = (
  steps: string[] = [],
  statuses?: ReadonlyMap<string, CompensationStatus>
): CompensationStatus | undefined => {
  let result: CompensationStatus | undefined;
  for (const step of steps) {
    const status = statuses?.get(step);
    if (status === "compensating") return status;
    if (status === "compensate_failed" || !result) result = status;
  }
  return result;
};

export const useNodeData = (
  step: Step,
  flowExecution: FlowExecutionData = {}
): NodeDataResult => {
  const {
    provenance,
    execution,
    compensationByStep,
    resolvedAttributes = [],
  } = flowExecution;

  const resolved = useMemo(
    () => new Set(resolvedAttributes),
    [resolvedAttributes]
  );

  const satisfied = useMemo(() => {
    if (!execution || execution.status === "pending") {
      return new Set<string>();
    }

    const inputs = new Set(Object.keys(execution.inputs || {}));
    return new Set(
      Object.entries(step.attributes)
        .filter(
          ([name, spec]) =>
            (spec.role === AttributeRole.Required ||
              spec.role === AttributeRole.Optional) &&
            inputs.has(getInputName(name, spec))
        )
        .map(([name]) => name)
    );
  }, [execution?.status, execution?.inputs, step.attributes]);

  const { compensationByAttribute, defaulted } = useMemo(() => {
    const compensationByAttribute = new Map<string, CompensationStatus>();
    const defaulted = new Set<string>();
    if (!execution) return { compensationByAttribute, defaulted };
    for (const [name, spec] of Object.entries(step.attributes)) {
      if (isProducerRole(spec.role)) {
        const status = compensationByStep?.get(step.id);
        if (status && provenance?.get(name)?.has(step.id)) {
          compensationByAttribute.set(name, status);
        }
        continue;
      }
      if (!satisfied.has(name) || execution.unsatisfied?.includes(name))
        continue;
      const source = execution.sources?.[name];
      if (source?.type === "default") defaulted.add(name);
      const status = sourceCompensation(source?.steps, compensationByStep);
      if (status) compensationByAttribute.set(name, status);
    }
    return { compensationByAttribute, defaulted };
  }, [compensationByStep, execution, provenance, satisfied, step]);

  return {
    compensationByAttribute,
    defaulted,
    execution,
    resolved,
    satisfied,
  };
};
