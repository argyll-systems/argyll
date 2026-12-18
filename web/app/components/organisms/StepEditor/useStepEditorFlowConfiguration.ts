import React from "react";
import { ExecutionPlan, GoalSets, Step } from "@/app/api";
import { useT } from "@/app/i18n";
import {
  useSpaceOptions,
  useSpaceScopedSteps,
} from "@/app/hooks/useSpaceOptions";
import { useSpaceSelection } from "@/app/store/flowStore";
import { useFlowFormStepFiltering } from "@/app/hooks/useFlowFormStepFiltering";

export interface StepEditorFlowConfigurationOptions {
  flowGoals: GoalSets;
  flowSpaceId: string;
  previewPlan: ExecutionPlan | null;
  setFlowGoals: (value: GoalSets) => void;
  setFlowSpaceId: (value: string) => void;
  stepId: string;
  steps: Step[];
}

const useFlowSpaceScope = (
  steps: Step[],
  flowSpaceId: string,
  stepId: string
) => {
  const t = useT();
  const spaceSelection = useSpaceSelection();
  const sortedSteps = React.useMemo(
    () => [...steps].sort((a, b) => a.name.localeCompare(b.name)),
    [steps]
  );
  const spaceOptions = useSpaceOptions(t("flowCreate.spaceAll"));
  const scopedSteps = useSpaceScopedSteps(sortedSteps, flowSpaceId || null);
  const displaySteps = React.useMemo(
    () => scopedSteps.filter((step) => step.id !== stepId),
    [scopedSteps, stepId]
  );
  return { spaceSelection, spaceOptions, displaySteps };
};

export const useStepEditorFlowConfiguration = ({
  flowGoals,
  flowSpaceId,
  previewPlan,
  setFlowGoals,
  setFlowSpaceId,
  stepId,
  steps,
}: StepEditorFlowConfigurationOptions) => {
  const lines = React.useMemo<GoalSets>(
    () => (flowGoals.length > 0 ? flowGoals : [[]]),
    [flowGoals]
  );
  const { spaceSelection, spaceOptions, displaySteps } = useFlowSpaceScope(
    steps,
    flowSpaceId,
    stepId
  );

  React.useEffect(() => {
    if (flowGoals.some((set) => set.includes(stepId))) {
      setFlowGoals(flowGoals.map((set) => set.filter((id) => id !== stepId)));
    }
  }, [flowGoals, setFlowGoals, stepId]);

  const { satisfied, blockedByStep, missingByStep } = useFlowFormStepFiltering(
    displaySteps,
    "{}",
    previewPlan
  );
  const context = React.useMemo(
    () => ({ satisfied, blockedByStep, missingByStep }),
    [satisfied, blockedByStep, missingByStep]
  );

  const handleLineChange = React.useCallback(
    (lineIdx: number, set: string[]) => {
      const next = lines
        .map((line, idx) => (idx === lineIdx ? set : line))
        .filter((line, idx) => line.length > 0 || idx === lines.length - 1);
      setFlowGoals(next);
    },
    [setFlowGoals, lines]
  );

  const handleSpaceChange = React.useCallback(
    (value: string) => {
      setFlowSpaceId(value);

      const selected = value ? spaceSelection[value] : null;
      const nextGoals = selected
        ? flowGoals.map((set) => set.filter((id) => selected.has(id)))
        : flowGoals;

      setFlowGoals(nextGoals);
    },
    [flowGoals, setFlowGoals, setFlowSpaceId, spaceSelection]
  );

  const handleRemoveSet = (idx: number) =>
    setFlowGoals(lines.filter((_, i) => i !== idx));
  const handleAddFallback = () => setFlowGoals([...lines, []]);

  const committedLines = lines.slice(0, -1);
  const activeLine = lines[lines.length - 1];
  const activeLineIdx = lines.length - 1;

  return {
    spaceOptions,
    displaySteps,
    context,
    committedLines,
    activeLine,
    activeLineIdx,
    handleLineChange,
    handleSpaceChange,
    handleRemoveSet,
    handleAddFallback,
  };
};
