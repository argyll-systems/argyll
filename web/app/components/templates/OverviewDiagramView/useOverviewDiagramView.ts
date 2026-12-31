import React from "react";
import { Step, toGoalSets } from "@/app/api";
import { useEdgeCalculation } from "@/app/hooks/useEdgeCalculation";
import { NodePositionScope } from "@/utils/nodePositioning";
import { useSpaceSelection } from "@/app/store/flowStore";
import { useUI } from "@/app/contexts/UIContext";
import { useDiagramSelection } from "@/app/contexts/DiagramSelectionContext";
import { useDiagramDetail } from "@/app/hooks/useDiagramDetail";
import { useViewportRestore } from "@/app/hooks/useViewportRestore";
import { activeGoalSet, upstreamSteps } from "@/utils/goalSets";
import { getStepsFromPlan } from "@/utils/planUtils";
import { hideTooltips } from "@/utils/tooltips";
import { useExecutionPlanPreview } from "./useExecutionPlanPreview";
import { useStepVisibility } from "./useStepVisibility";
import { useNodeCalculation } from "./useNodeCalculation";
import { useAutoLayout } from "./useAutoLayout";
import { useLayoutPlan } from "./useLayoutPlan";
import { useDiagramNodes } from "./useDiagramNodes";
import { useDiagramShortcuts } from "./useDiagramShortcuts";

const usePreviewRefresh = (
  steps: Step[],
  goalSteps: string[][],
  previewPlan: unknown
) => {
  const { updatePreviewPlan, flowInit } = useUI();
  const previousSteps = React.useRef(steps);
  React.useEffect(() => {
    if (steps === previousSteps.current) return;
    previousSteps.current = steps;
    if (previewPlan && goalSteps.some((set) => set.length)) {
      void updatePreviewPlan(goalSteps, flowInit);
    }
  }, [steps, goalSteps, previewPlan, flowInit, updatePreviewPlan]);
};

const useDiagramScope = () => {
  const { spaceId } = useUI();
  const spaceSelection = useSpaceSelection();
  const selected = spaceId ? spaceSelection[spaceId] : null;
  const viewportKey = spaceId ? `space:${spaceId}` : "overview";
  const positionScope = React.useMemo<NodePositionScope>(
    () => (spaceId ? { type: "space", spaceId } : { type: "overview" }),
    [spaceId]
  );
  return { selected, viewportKey, positionScope };
};

const useHighlightScope = (steps: Step[], selected: Set<string> | null) => {
  const { highlightedStepIds, setHighlightedStepIds, setSpaceId } = useUI();
  React.useEffect(() => {
    if (!selected) return;
    const isOutsideSpace = steps.some(
      ({ id }) => highlightedStepIds.includes(id) && !selected.has(id)
    );
    if (!isOutsideSpace) return;
    setSpaceId(null);
    setHighlightedStepIds(highlightedStepIds);
  }, [steps, selected, highlightedStepIds, setHighlightedStepIds, setSpaceId]);
};

export const useOverviewDiagramView = (steps: Step[]) => {
  const { goalSteps, setGoalSteps } = useDiagramSelection();
  const goalStepIds = React.useMemo(() => goalSteps.flat(), [goalSteps]);
  const {
    diagramContainerRef,
    activePreviewAttribute,
    setHoveredPreviewAttribute,
    hoveredGoalSet,
    highlightedStepIds,
    cancelHighlight,
  } = useUI();
  const handleNodeDragStart = React.useCallback(() => {
    hideTooltips();
    setHoveredPreviewAttribute(null);
    cancelHighlight();
  }, [setHoveredPreviewAttribute, cancelHighlight]);
  const handleNodeDragStop = React.useCallback((e: MouseEvent | TouchEvent) => {
    const point = "changedTouches" in e ? e.changedTouches[0] : e;
    document
      .elementFromPoint(point.clientX, point.clientY)
      ?.dispatchEvent(new MouseEvent("mouseover", { bubbles: true }));
  }, []);
  const previewGoalIndex = hoveredGoalSet ?? Math.max(0, goalSteps.length - 1);
  const previewGoals = React.useMemo(
    () => goalSteps[previewGoalIndex] ?? [],
    [goalSteps, previewGoalIndex]
  );
  const activeGoalStepId = activeGoalSet(goalSteps).at(-1) ?? null;
  const { selected, viewportKey, positionScope } = useDiagramScope();
  const {
    previewPlan: fetchedPlan,
    handleStepClick,
    clearActiveSet,
  } = useExecutionPlanPreview(steps, goalSteps, setGoalSteps);

  usePreviewRefresh(steps, goalSteps, fetchedPlan);
  useHighlightScope(steps, selected);

  const previewPlan = React.useMemo(() => {
    if (!fetchedPlan) return null;
    const planned = toGoalSets(fetchedPlan.goals).flat();
    return previewGoals.every((id) => planned.includes(id))
      ? fetchedPlan
      : null;
  }, [fetchedPlan, previewGoals]);

  const { visibleSteps, previewStepIds } = useStepVisibility(
    steps,
    previewPlan,
    selected
  );

  const focusedStepIds = React.useMemo(() => {
    if (!previewPlan) return previewStepIds;
    const plannedSteps = getStepsFromPlan(previewPlan);
    return new Set([
      ...previewGoals,
      ...upstreamSteps(plannedSteps, previewGoals),
    ]);
  }, [previewGoals, previewPlan, previewStepIds]);

  const initialNodes = useNodeCalculation({
    visibleSteps,
    selectedStepIds: previewGoals,
    previewPlan,
    previewStepIds: focusedStepIds,
    onStepClick: handleStepClick,
    diagramContainerRef,
    scope: positionScope,
  });

  const initialEdges = useEdgeCalculation(
    visibleSteps,
    focusedStepIds,
    activePreviewAttribute
  );
  const { diagramDetail, visibleEdges } = useDiagramDetail(initialEdges);

  const { plan } = useLayoutPlan(visibleSteps, positionScope);
  const previewStepCount = focusedStepIds?.size ?? 0;
  const shouldShowPreviewHud = !!previewPlan && goalStepIds.length > 0;

  const arrangedNodes = useAutoLayout(initialNodes, initialEdges, plan);

  const { nodes, handleNodesChange } = useDiagramNodes(
    arrangedNodes,
    positionScope
  );

  const handleViewportChange = useViewportRestore(
    viewportKey,
    nodes,
    highlightedStepIds
  );

  useDiagramShortcuts({
    nodes,
    activeGoalStepId,
    handleStepClick,
    diagramContainerRef,
  });

  return {
    diagramContainerRef,
    diagramDetail,
    nodes,
    visibleEdges,
    isEmpty: !visibleSteps || visibleSteps.length === 0,
    handleNodesChange,
    handleNodeDragStart,
    handleNodeDragStop,
    handlePaneClick: clearActiveSet,
    handleViewportChange,
    shouldShowPreviewHud,
    previewGoalIndex,
    previewGoalCount: previewGoals.length,
    previewStepCount,
  };
};
