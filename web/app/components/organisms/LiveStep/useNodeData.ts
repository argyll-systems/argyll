import { useMemo } from "react";
import type { CompensationStatus } from "@/app/hooks/useStepProgress";
import {
  AttributeRole,
  Step,
  FlowContext,
  ExecutionResult,
  InputCollect,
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
  executionsByStep?: ReadonlyMap<string, ExecutionResult>;
}

interface InputProgress {
  isDeclared: boolean;
  isFinished: boolean;
  fulfilledAt: number;
}

const completedAt = (execution?: ExecutionResult): number =>
  Date.parse(execution?.completed_at ?? "");

const getInputProgress = (
  name: string,
  collect: InputCollect,
  { plan, state }: FlowContext,
  executions?: ReadonlyMap<string, ExecutionResult>
): InputProgress => {
  const isDeclared = name in (plan?.init ?? {});
  const providers = isDeclared ? [] : (plan?.attributes[name]?.providers ?? []);
  const outcomes = providers.map((id) => executions?.get(id));
  const isFinished = outcomes.every(
    (outcome) =>
      outcome && outcome.status !== "pending" && outcome.status !== "active"
  );
  const haveAllSupplied = outcomes.every(
    (outcome) =>
      outcome?.status === "completed" && name in (outcome.outputs ?? {})
  );
  const values = state?.[name] ?? [];
  const hasValue = values.length > 0;

  if (collect === "first") {
    const producer = values[0]?.step;
    const at = producer ? completedAt(executions?.get(producer)) : 0;
    return { isDeclared, isFinished, fulfilledAt: hasValue ? at : Infinity };
  }

  const isFulfilled =
    isFinished &&
    (collect === "any" ||
      (collect === "all"
        ? haveAllSupplied && (hasValue || isDeclared)
        : hasValue));
  const fulfilledAt = isFulfilled
    ? Math.max(0, ...outcomes.map(completedAt))
    : Infinity;
  return { isDeclared, isFinished, fulfilledAt };
};

const getSettledInputs = (
  step: Step,
  flow: FlowContext,
  executions?: ReadonlyMap<string, ExecutionResult>
): Set<string> => {
  const settled = new Set<string>();
  const specs = Object.entries(step.attributes);
  let readyAt = 0;

  for (const [name, spec] of specs) {
    if (spec.role !== AttributeRole.Required) continue;
    const collect = spec.required?.collect || "first";
    const progress = getInputProgress(name, collect, flow, executions);
    readyAt = Math.max(readyAt, progress.fulfilledAt);
    const isMatchUnknown =
      !!spec.match && collect === "first" && !progress.isFinished;
    if (Number.isFinite(progress.fulfilledAt) && !isMatchUnknown) {
      settled.add(name);
    }
  }

  for (const [name, spec] of specs) {
    if (spec.role !== AttributeRole.Optional) continue;
    const collect = spec.optional?.collect || "first";
    const progress = getInputProgress(name, collect, flow, executions);
    const acceptsNoMatch =
      collect === "any" || (collect === "all" && progress.isDeclared);
    const isInTime =
      Number.isFinite(progress.fulfilledAt) &&
      progress.fulfilledAt <= readyAt + (spec.optional?.deadline ?? 0);
    if (isInTime && (!spec.match || acceptsNoMatch)) settled.add(name);
  }

  return settled;
};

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
    executionsByStep,
    flowData,
  } = flowExecution;

  const resolved = useMemo(
    () => new Set(resolvedAttributes),
    [resolvedAttributes]
  );

  const satisfied = useMemo(() => {
    if (!execution) {
      return new Set<string>();
    }

    if (execution.status === "pending") {
      return flowData?.plan
        ? getSettledInputs(step, flowData, executionsByStep)
        : new Set<string>();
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
  }, [execution?.status, execution?.inputs, step, flowData, executionsByStep]);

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
