import { useMemo } from "react";
import type { CompensationStatus } from "@/app/hooks/useStepProgress";
import { valuesEqual } from "@/utils/inputFormatUtils";
import {
  AttributeRole,
  Step,
  FlowContext,
  ExecutionResult,
  AttributeSpec,
  AttributeValue,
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
  executionsByStep?: ReadonlyMap<string, ExecutionResult>;
  compensationByStep?: ReadonlyMap<string, CompensationStatus>;
  resolvedAttributes?: string[];
}

const completionSeq = (
  executionsByStep: FlowExecutionData["executionsByStep"],
  step?: string
): number => (step && executionsByStep?.get(step)?.completion_seq) || 0;

const selectedValues = (
  values: AttributeValue[],
  spec: AttributeSpec,
  input: unknown
): AttributeValue[] => {
  const config = spec.required ?? spec.optional;
  const collect = config?.collect ?? "first";
  if (collect === "none") return [];
  const isCollection = collect === "some" || collect === "all";
  if (config?.mapping?.selector) {
    if (spec.match && values.length > 1) return [];
    if (isCollection) return values;
    return collect === "last" ? values.slice(-1) : values.slice(0, 1);
  }
  if (!isCollection) {
    const matches = ({ value }: AttributeValue) => valuesEqual(input, value);
    const source =
      collect === "last" ? values.findLast(matches) : values.find(matches);
    return source ? [source] : [];
  }
  if (!Array.isArray(input)) return [];
  const selected: AttributeValue[] = [];
  for (const candidate of values) {
    if (selected.length === input.length) break;
    if (valuesEqual(input[selected.length], candidate.value))
      selected.push(candidate);
  }
  return selected.length === input.length ? selected : [];
};

const requiredReadySeq = (
  step: Step,
  execution: ExecutionResult,
  { flowData, executionsByStep }: FlowExecutionData
): number => {
  let ready = 0;
  for (const [name, spec] of Object.entries(step.attributes)) {
    if (spec.role !== AttributeRole.Required) continue;
    let producers = flowData?.plan?.attributes?.[name]?.providers ?? [];
    if ((spec.required?.collect ?? "first") === "first") {
      const values = flowData?.state[name] ?? [];
      const input = execution.inputs[getInputName(name, spec)];
      const source = selectedValues(values, spec, input)[0] ?? values[0];
      producers = source?.step ? [source.step] : [];
    }
    for (const producer of producers) {
      ready = Math.max(ready, completionSeq(executionsByStep, producer));
    }
  }
  return ready;
};

const usedDefault = (
  spec: AttributeSpec,
  available: AttributeValue[],
  sources: AttributeValue[]
): boolean => {
  if (!spec.optional?.default) return false;
  const candidates = spec.optional.mapping?.selector ? available : sources;
  return candidates.length === 0;
};

const sourceCompensation = (
  sources: AttributeValue[],
  statuses?: ReadonlyMap<string, CompensationStatus>
): CompensationStatus | undefined => {
  let result: CompensationStatus | undefined;
  for (const source of sources) {
    if (!source.step) continue;
    const status = statuses?.get(source.step);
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
    flowData,
    provenance,
    execution,
    executionsByStep,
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
    const startedAt = execution.start_seq || execution.completion_seq || 0;
    let readyAt: number | undefined;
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
      if (!compensationByStep?.size && !spec.optional?.default) continue;
      const input = execution.inputs[getInputName(name, spec)];
      let available = flowData?.state[name] ?? [];
      if (spec.role === AttributeRole.Optional) {
        readyAt ??= requiredReadySeq(step, execution, {
          flowData,
          executionsByStep,
        });
        const decidedAt = spec.optional?.deadline ? startedAt : readyAt;
        available = available.filter(({ step: producer }) => {
          if (!producer) return true;
          const producedAt = completionSeq(executionsByStep, producer);
          return producedAt > 0 && producedAt <= decidedAt;
        });
      }
      const sources = selectedValues(available, spec, input);
      if (usedDefault(spec, available, sources)) defaulted.add(name);
      const status = sourceCompensation(sources, compensationByStep);
      if (status) compensationByAttribute.set(name, status);
    }
    return { compensationByAttribute, defaulted };
  }, [
    compensationByStep,
    execution,
    executionsByStep,
    flowData?.plan,
    flowData?.state,
    provenance,
    satisfied,
    step,
  ]);

  return {
    compensationByAttribute,
    defaulted,
    execution,
    resolved,
    satisfied,
  };
};
