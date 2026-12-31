import { useEffect } from "react";
import { useReactFlow } from "@xyflow/react";
import { useDiagramViewport } from "@/app/hooks/useDiagramViewport";
import { useFitView } from "@/app/hooks/useFitView";

const NO_STEPS: string[] = [];

export const useViewportRestore = (
  viewportKey: string,
  nodes: { id: string }[],
  focusStepIds = NO_STEPS
) => {
  const reactFlowInstance = useReactFlow();
  const fitView = useFitView();
  const {
    handleViewportChange,
    shouldFitView,
    savedViewport,
    markRestored,
    requestFit,
    markFitApplied,
  } = useDiagramViewport(viewportKey);
  const focusCount = nodes.filter(({ id }) => focusStepIds.includes(id)).length;

  useEffect(() => {
    if (focusCount > 0) requestFit();
  }, [focusCount, focusStepIds, requestFit]);

  useEffect(() => {
    if (savedViewport && reactFlowInstance) {
      reactFlowInstance.setViewport(savedViewport);
      requestAnimationFrame(() => markRestored());
    }
  }, [reactFlowInstance, savedViewport, markRestored]);

  useEffect(() => {
    const canFit = shouldFitView && !!reactFlowInstance && nodes.length > 0;
    if (!canFit) return;

    let frameA = 0;
    let frameB = 0;

    frameA = requestAnimationFrame(() => {
      frameB = requestAnimationFrame(() => {
        fitView(focusCount > 0 ? focusStepIds : undefined);
        markFitApplied();
      });
    });

    return () => {
      if (frameA) {
        cancelAnimationFrame(frameA);
      }
      if (frameB) {
        cancelAnimationFrame(frameB);
      }
    };
  }, [fitView, shouldFitView, nodes, focusCount, focusStepIds, markFitApplied]);

  return handleViewportChange;
};
