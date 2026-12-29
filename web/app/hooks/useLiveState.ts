import { useMemo } from "react";
import { ExecutionResult, FlowContext } from "@/app/api";
import {
  getCompensationStatus,
  type CompensationStatus,
} from "./useStepProgress";
import { buildProvenanceMap } from "@/utils/stepNodeUtils";

export interface LiveState {
  executionsByStep: ReadonlyMap<string, ExecutionResult>;
  compensationByStep: ReadonlyMap<string, CompensationStatus>;
  provenance: ReadonlyMap<string, ReadonlySet<string>>;
}

export const useLiveState = (
  executions: ExecutionResult[],
  flowState?: FlowContext["state"]
): LiveState => {
  const provenance = useMemo(() => buildProvenanceMap(flowState), [flowState]);
  const byStep = useMemo(() => {
    const executionsByStep = new Map<string, ExecutionResult>();
    const compensationByStep = new Map<string, CompensationStatus>();
    for (const execution of executions) {
      executionsByStep.set(execution.step_id, execution);
      const status = getCompensationStatus(execution);
      if (status) compensationByStep.set(execution.step_id, status);
    }
    return { executionsByStep, compensationByStep };
  }, [executions]);

  return useMemo(() => ({ ...byStep, provenance }), [byStep, provenance]);
};
