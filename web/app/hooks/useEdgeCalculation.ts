import { useMemo } from "react";
import { Edge } from "@xyflow/react";
import { Step } from "@/app/api";
import type { LiveState } from "./useLiveState";
import type { CompensationStatus } from "./useStepProgress";
import {
  ANIMATED_EDGE_CLASS,
  STEP_LAYOUT,
  EDGE_COLORS,
} from "@/constants/layout";
import {
  buildOutputProducerMap,
  listStepInputs,
  type StepInput,
} from "@/utils/stepDependencyGraph";

interface EdgeConnection {
  fromStepID: string;
  toStep: Step;
  input: StepInput;
}

interface EdgeViewState {
  previewStepIds: Set<string> | null | undefined;
  focusedAttributeName: string | null | undefined;
  live: LiveState | undefined;
}

type EdgeStatus = "used" | "compensated" | "failed" | "unsupplied" | "unused";

const COMPENSATION_EDGE_STATUS: Record<CompensationStatus, EdgeStatus> = {
  compensating: "compensated",
  compensated: "compensated",
  compensate_failed: "failed",
};

const getEdgeStatus = (
  { fromStepID, toStep, input }: EdgeConnection,
  { executionsByStep, compensationByStep, provenance }: LiveState
): EdgeStatus | undefined => {
  const producer = executionsByStep.get(fromStepID);
  const consumer = executionsByStep.get(toStep.id);
  const source = consumer?.sources?.[input.name];
  const compensation = compensationByStep.get(fromStepID);
  if (compensation) return COMPENSATION_EDGE_STATUS[compensation];
  if (source?.steps?.includes(fromStepID)) return "used";

  const isSupplied = !!provenance.get(input.name)?.has(fromStepID);
  const isFinished =
    producer?.status === "completed" || producer?.status === "skipped";
  if (isFinished && !isSupplied) return "unsupplied";
  const hasFailedWithoutSource =
    producer?.status === "failed" && !isSupplied && !source;
  if (hasFailedWithoutSource) return "failed";
  if (consumer && consumer.status !== "pending") return "unused";
  return isSupplied ? "used" : undefined;
};

const getEdgeColor = (
  kind: "optional" | "required",
  status?: EdgeStatus
): string => {
  if (status === "unused") return EDGE_COLORS.GRAYED;
  if (status) return `var(--color-edge-${kind}-${status})`;
  return kind === "optional" ? EDGE_COLORS.OPTIONAL : EDGE_COLORS.REQUIRED;
};

const buildEdge = (
  connection: EdgeConnection,
  viewState: EdgeViewState
): Edge => {
  const { fromStepID, toStep, input } = connection;
  const { previewStepIds, focusedAttributeName, live } = viewState;
  const isInPlan = previewStepIds
    ? previewStepIds.has(fromStepID) && previewStepIds.has(toStep.id)
    : false;
  const isOutOfPlan = !!previewStepIds && !isInPlan;
  const isFocusedAttribute = focusedAttributeName === input.name;

  const status = isOutOfPlan
    ? "unused"
    : live && getEdgeStatus(connection, live);
  const kind = input.isOptional ? "optional" : "required";
  const strokeColor = getEdgeColor(kind, status);
  const isWorking =
    !status && live?.executionsByStep.get(fromStepID)?.status === "active";
  const isAnimated = isWorking || (isFocusedAttribute && !isOutOfPlan);
  const isIdle = status === "unused" || status === "unsupplied";

  const baseZIndex =
    isInPlan && !isIdle
      ? STEP_LAYOUT.EDGE_FOCUSED_Z_INDEX
      : STEP_LAYOUT.EDGE_Z_INDEX;

  return {
    id: `${fromStepID}-${toStep.id}-${input.name}`,
    source: fromStepID,
    target: toStep.id,
    sourceHandle: `output-${input.name}`,
    targetHandle: `input-${kind}-${input.name}`,
    type: "smoothstep",
    style: {
      stroke: strokeColor,
      strokeWidth: STEP_LAYOUT.EDGE_WIDTH,
      strokeDasharray: input.isOptional ? "var(--edge-dot-pattern)" : undefined,
      strokeLinecap: input.isOptional ? "round" : undefined,
    },
    markerEnd: {
      type: "arrow" as const,
      color: strokeColor,
      strokeWidth: STEP_LAYOUT.EDGE_MARKER_WIDTH,
    },
    data: { isInPlan },
    zIndex: input.isOptional
      ? baseZIndex
      : baseZIndex + STEP_LAYOUT.REQUIRED_EDGE_Z_OFFSET,
    className: isAnimated ? ANIMATED_EDGE_CLASS : undefined,
  };
};

export const useEdgeCalculation = (
  visibleSteps: Step[],
  previewStepIds?: Set<string> | null,
  focusedAttributeName?: string | null,
  live?: LiveState
) => {
  const connections = useMemo(() => {
    const result: EdgeConnection[] = [];
    const producers = buildOutputProducerMap(visibleSteps);
    for (const toStep of visibleSteps) {
      for (const input of listStepInputs(toStep)) {
        for (const fromStepID of producers.get(input.name) ?? []) {
          if (fromStepID === toStep.id) continue;
          result.push({ fromStepID, toStep, input });
        }
      }
    }
    return result;
  }, [visibleSteps]);

  return useMemo(() => {
    const view = { previewStepIds, focusedAttributeName, live };
    return connections.map((connection) => buildEdge(connection, view));
  }, [connections, previewStepIds, focusedAttributeName, live]);
};
