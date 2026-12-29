import { useMemo, useRef } from "react";
import { Step, FlowContext } from "@/app/api";
import { getStepsFromPlan } from "@/utils/planUtils";

export interface StepVisibilityResult {
  visibleSteps: Step[];
}

export function useStepVisibility(
  steps: Step[] = [],
  flowData?: FlowContext | null
): StepVisibilityResult {
  const flowId = flowData?.id ?? null;
  const planStepsRef = useRef<Step[] | null>(null);
  const lastFlowIdRef = useRef<string | null>(null);

  if (lastFlowIdRef.current !== flowId) {
    planStepsRef.current = null;
    lastFlowIdRef.current = flowId;
  }

  const plan = flowData?.plan;
  const planSteps = useMemo(() => getStepsFromPlan(plan), [plan]);

  if (planSteps.length) {
    planStepsRef.current = planSteps;
  }

  return {
    visibleSteps: planStepsRef.current || steps,
  };
}
