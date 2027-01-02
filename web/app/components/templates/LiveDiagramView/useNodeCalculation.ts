import React, { useMemo } from "react";
import { Node, useReactFlow } from "@xyflow/react";
import { toGoalSets, Step, FlowContext } from "@/app/api";
import { STEP_LAYOUT } from "@/constants/layout";
import { loadNodePositions, NodePositions } from "@/utils/nodePositioning";
import {
  buildOutputProducerMap,
  buildStepGraph,
  calculateStepLevels,
} from "@/utils/stepDependencyGraph";
import { calculateWidgetHeightFromAttributes } from "@/utils/stepLayout";
import type { LiveState } from "@/app/hooks/useLiveState";
import { currentGoalScope, currentGoalSet } from "@/utils/goalSets";

export interface NodeCalculationOptions {
  visibleSteps: Step[];
  flowData?: FlowContext | null;
  live?: LiveState;
  resolvedAttributes?: string[];
  diagramContainerRef?: React.RefObject<HTMLDivElement | null>;
  spaceId?: string | null;
}

export const useNodeCalculation = ({
  visibleSteps,
  flowData,
  live,
  resolvedAttributes,
  diagramContainerRef,
  spaceId,
}: NodeCalculationOptions) => {
  const { getInternalNode } = useReactFlow();

  const flowId = flowData?.id;
  const goals = flowData?.plan?.goals;
  const goalSets = useMemo(() => toGoalSets(goals), [goals]);
  const current = currentGoalSet(goalSets, live?.executionsByStep);
  const goalScope = useMemo(
    () => currentGoalScope(visibleSteps, current),
    [visibleSteps, current]
  );

  const layout = useMemo(() => {
    const savedPositions = flowId ? flowPositions(flowId, spaceId) : {};
    const goalIds = new Set(goalSets.flat());
    const producerMap = buildOutputProducerMap(visibleSteps);
    const { dependencies } = buildStepGraph(visibleSteps, producerMap);
    const levels = calculateStepLevels(visibleSteps, dependencies);

    const levelGroups = new Map<number, string[]>();
    levels.forEach((level, stepID) => {
      if (!levelGroups.has(level)) levelGroups.set(level, []);
      levelGroups.get(level)?.push(stepID);
    });

    return visibleSteps.map((step) => {
      let position;
      if (savedPositions[step.id]) {
        position = savedPositions[step.id];
      } else {
        const level = levels.get(step.id) || 0;
        const levelSteps = levelGroups.get(level) || [];
        const indexInLevel = levelSteps.indexOf(step.id);
        const levelSize = levelSteps.length;
        const widgetHeight = calculateWidgetHeightFromAttributes(
          step.attributes
        );

        const col = level;
        const row = indexInLevel - (levelSize - 1) / 2;

        position = {
          x: col * STEP_LAYOUT.HORIZONTAL_SPACING,
          y:
            row * (widgetHeight + STEP_LAYOUT.VERTICAL_SPACING) +
            STEP_LAYOUT.VERTICAL_OFFSET,
        };
      }

      return {
        step,
        position,
        isStartingPoint: !dependencies.get(step.id)?.length,
        isGoalStep: goalIds.has(step.id),
      };
    });
  }, [visibleSteps, flowId, spaceId, goalSets]);

  return useMemo(
    () =>
      layout.map(({ step, position, isStartingPoint, isGoalStep }): Node => ({
        id: step.id,
        position,
        data: {
          step,
          selected: false,
          flowData,
          execution: live?.executionsByStep.get(step.id),
          executionsByStep: live?.executionsByStep,
          compensationByStep: live?.compensationByStep,
          provenance: live?.provenance,
          resolvedAttributes,
          isGoalStep,
          isStartingPoint,
          isOutsideGoalScope: !goalScope.has(step.id),
          diagramContainerRef,
        },
        type: "stepNode",
        measured: getInternalNode(step.id)?.measured,
      })),
    [
      layout,
      goalScope,
      flowData,
      live,
      resolvedAttributes,
      diagramContainerRef,
      getInternalNode,
    ]
  );
};

// A Flow started outside the UI has no positions of its own, so each Step falls
// back to the viewed Space, then the overview, then the calculated placement
const flowPositions = (
  flowId: string,
  spaceId?: string | null
): NodePositions => ({
  ...loadNodePositions({ type: "overview" }),
  ...(spaceId ? loadNodePositions({ type: "space", spaceId }) : {}),
  ...loadNodePositions({ type: "flow", flowId }),
});
