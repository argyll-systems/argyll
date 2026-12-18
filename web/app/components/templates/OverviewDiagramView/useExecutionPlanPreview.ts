import { useCallback } from "react";
import { ExecutionPlan, GoalSets, Step } from "@/app/api";
import { useUI } from "@/app/contexts/UIContext";
import {
  activeGoalSet,
  nonEmptyGoalSets,
  toggleGoal,
  upstreamSteps,
  withActiveGoalSet,
} from "@/utils/goalSets";

export interface UseExecutionPlanPreviewReturn {
  previewPlan: ExecutionPlan | null;
  handleStepClick: (
    stepId: string,
    options?: { additive?: boolean }
  ) => Promise<void>;
  clearActiveSet: () => Promise<void>;
}

export function useExecutionPlanPreview(
  steps: Step[],
  goalSteps: GoalSets,
  setGoalSteps: (goals: GoalSets) => void
): UseExecutionPlanPreviewReturn {
  const { previewPlan, updatePreviewPlan, clearPreviewPlan, flowInit } =
    useUI();

  const applyActiveSet = useCallback(
    async (set: string[]) => {
      const nextGoals = withActiveGoalSet(goalSteps, set);
      setGoalSteps(nextGoals);
      if (nonEmptyGoalSets(nextGoals).length === 0) {
        clearPreviewPlan();
        return;
      }
      await updatePreviewPlan(nextGoals, flowInit);
    },
    [goalSteps, setGoalSteps, updatePreviewPlan, clearPreviewPlan, flowInit]
  );

  const handleStepClick = useCallback(
    async (stepId: string, options?: { additive?: boolean }) => {
      const isAdditive = options?.additive ?? false;
      const active = activeGoalSet(goalSteps);

      if (isAdditive) {
        const isIncludedByActiveSet =
          upstreamSteps(steps, active).has(stepId) && !active.includes(stepId);
        if (isIncludedByActiveSet) {
          return;
        }

        await applyActiveSet(toggleGoal(steps, active, stepId));
        return;
      }

      const isSoleGoal = active.length === 1 && active[0] === stepId;
      const isCurrentlySingleSelection = isSoleGoal && previewPlan !== null;
      await applyActiveSet(isCurrentlySingleSelection ? [] : [stepId]);
    },
    [goalSteps, applyActiveSet, steps, previewPlan]
  );

  const clearActiveSet = useCallback(async () => {
    if (activeGoalSet(goalSteps).length === 0) return;
    await applyActiveSet([]);
  }, [goalSteps, applyActiveSet]);

  return {
    previewPlan,
    handleStepClick,
    clearActiveSet,
  };
}
