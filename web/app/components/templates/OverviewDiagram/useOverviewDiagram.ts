import React from "react";
import { useNavigate } from "react-router-dom";
import { Step } from "@/app/api";
import { isStepEditable } from "@/app/components/organisms/OverviewStep/useWidget";
import { useUI } from "@/app/contexts/UIContext";
import { useStepEditorContext } from "@/app/contexts/StepEditorContext";
import { useChatAction } from "@/app/hooks/useChatAction";
import { useSteps, useUpsertStep } from "@/app/store/flowStore";

export const useOverviewDiagram = (
  openEditor: ReturnType<typeof useStepEditorContext>["openEditor"]
) => {
  const steps = useSteps();
  const applyStepUpdate = useUpsertStep();
  const navigate = useNavigate();
  const diagramContainerRef = React.useRef<HTMLDivElement>(null);
  const { goalSteps, setGoalSteps, setHighlightedStepIds, panelRef } = useUI();

  const handleCreateStep = React.useCallback(
    (draft?: Step) => {
      openEditor({
        step: null,
        diagramContainerRef,
        onUpdate: applyStepUpdate,
        draft,
      });
    },
    [applyStepUpdate, openEditor]
  );

  useChatAction({
    step: (ids) => {
      setHighlightedStepIds(ids);
      if (ids.length > 1) return;
      const step = steps.find((candidate) => candidate.id === ids[0]);
      if (!step || !isStepEditable(step)) return;
      openEditor({ step, diagramContainerRef, onUpdate: applyStepUpdate });
    },
    flow: ([id]) => navigate(`/flow/${id}`),
  });

  return {
    steps,
    diagramContainerRef,
    panelRef,
    selection: { goalSteps, setGoalSteps },
    handleCreateStep,
  };
};
