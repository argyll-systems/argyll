import { renderHook } from "@testing-library/react";
import { useNodeCalculation } from "./useNodeCalculation";
import type { LiveState } from "@/app/hooks/useLiveState";
import { AttributeRole, FlowContext, Step } from "@/app/api";
import { STEP_LAYOUT } from "@/constants/layout";
import { loadNodePositions } from "@/utils/nodePositioning";

jest.mock("@/utils/nodePositioning", () => ({
  loadNodePositions: jest.fn(),
}));

const mockGetInternalNode = jest.fn();

jest.mock("@xyflow/react", () => ({
  useReactFlow: () => ({ getInternalNode: mockGetInternalNode }),
}));

describe("useNodeCalculation", () => {
  const loadNodePositionsMock = loadNodePositions as jest.Mock;
  const flowData: FlowContext = {
    id: "flow-1",
    status: "active",
    state: {},
    started_at: "2024-01-01T00:00:00Z",
    plan: {
      goals: { steps: ["step-2"] },
      required: [],
      steps: {},
      attributes: {},
    },
  };
  const executions = [{ step_id: "step-1" }] as any[];
  const live: LiveState = {
    executionsByStep: new Map([["step-1", executions[0]]]),
    compensationByStep: new Map(),
    provenance: new Map(),
  };
  const resolvedAttributes = ["data"];
  const diagramContainerRef = { current: null };

  const sectionHeightFor = (count: number) => {
    if (count === 0) return 0;
    return STEP_LAYOUT.SECTION_HEIGHT + count * STEP_LAYOUT.ARG_LINE_HEIGHT;
  };

  beforeEach(() => {
    jest.clearAllMocks();
    mockGetInternalNode.mockReset();
    loadNodePositionsMock.mockReturnValue({});
  });

  test("uses saved positions when available", () => {
    const savedPosition = { x: 10, y: 20 };
    const steps: Step[] = [
      { id: "step-1", name: "Step 1", type: "service", attributes: {} },
    ];

    loadNodePositionsMock.mockReturnValue({ "step-1": savedPosition });

    const { result } = renderHook(() =>
      useNodeCalculation({ visibleSteps: steps, flowData })
    );

    expect(loadNodePositionsMock).toHaveBeenCalledWith({
      type: "flow",
      flowId: "flow-1",
    });
    expect(result.current[0].position).toEqual(savedPosition);
  });

  test("falls back from Flow to Space to overview positions", () => {
    const positions: Record<string, Record<string, unknown>> = {
      flow: { a: { x: 1, y: 1 } },
      space: { a: { x: 2, y: 2 }, b: { x: 2, y: 2 } },
      overview: { a: { x: 3, y: 3 }, b: { x: 3, y: 3 }, c: { x: 3, y: 3 } },
    };
    loadNodePositionsMock.mockImplementation(
      (scope: { type: string }) => positions[scope.type]
    );
    const steps: Step[] = ["a", "b", "c", "d"].map((id) => ({
      id,
      name: id,
      type: "service",
      attributes: {},
    }));

    const { result } = renderHook(() =>
      useNodeCalculation({ visibleSteps: steps, flowData, spaceId: "risk" })
    );

    expect(loadNodePositionsMock).toHaveBeenCalledWith({
      type: "space",
      spaceId: "risk",
    });
    const [a, b, c, d] = result.current.map((node) => node.position);
    expect(a).toEqual({ x: 1, y: 1 });
    expect(b).toEqual({ x: 2, y: 2 });
    expect(c).toEqual({ x: 3, y: 3 });
    expect(d.x).toBe(0);
    expect([a, b, c]).not.toContainEqual(d);
  });

  test("sets dependency metadata and levels", () => {
    const steps: Step[] = [
      {
        id: "step-1",
        name: "Step 1",
        type: "service",
        attributes: { data: { role: AttributeRole.Output } },
      },
      {
        id: "step-2",
        name: "Step 2",
        type: "service",
        attributes: { data: { role: AttributeRole.Required } },
      },
    ];

    const { result } = renderHook(() =>
      useNodeCalculation({
        visibleSteps: steps,
        flowData,
        live,
        resolvedAttributes,
        diagramContainerRef,
      })
    );

    expect(loadNodePositionsMock).toHaveBeenCalledWith({
      type: "flow",
      flowId: "flow-1",
    });
    const [first, second] = result.current;

    expect(first.data.isStartingPoint).toBe(true);
    expect(second.data.isStartingPoint).toBe(false);
    expect(first.data.isGoalStep).toBe(false);
    expect(second.data.isGoalStep).toBe(true);
    expect(first.data.execution).toBe(executions[0]);
    expect(second.data.execution).toBeUndefined();
    [first, second].forEach(({ data }) => {
      expect(data.compensationByStep).toBe(live.compensationByStep);
      expect(data.provenance).toBe(live.provenance);
    });
    expect(second.data.resolvedAttributes).toBe(resolvedAttributes);
    expect(second.data.diagramContainerRef).toBe(diagramContainerRef);

    expect(first.position).toEqual({
      x: 0,
      y: STEP_LAYOUT.VERTICAL_OFFSET,
    });
    expect(second.position).toEqual({
      x: STEP_LAYOUT.HORIZONTAL_SPACING,
      y: STEP_LAYOUT.VERTICAL_OFFSET,
    });
  });

  test("grays out Steps outside the current Goal set", () => {
    const steps: Step[] = [
      {
        id: "step-1",
        name: "Step 1",
        type: "service",
        attributes: { data: { role: AttributeRole.Output } },
      },
      {
        id: "step-2",
        name: "Step 2",
        type: "service",
        attributes: { data: { role: AttributeRole.Required } },
      },
      { id: "step-3", name: "Step 3", type: "service", attributes: {} },
    ];
    const fallbackFlow: FlowContext = {
      ...flowData,
      plan: {
        ...flowData.plan!,
        goals: { steps: ["step-2"], else: { steps: ["step-3"] } },
      },
    };
    const { result, rerender } = renderHook(
      (live: LiveState) =>
        useNodeCalculation({
          visibleSteps: steps,
          flowData: fallbackFlow,
          live,
        }),
      { initialProps: live }
    );
    const outside = () =>
      result.current.map((node) => node.data.isOutsideGoalScope);
    const position = result.current[0].position;
    expect(outside()).toEqual([false, false, true]);
    loadNodePositionsMock.mockClear();

    const failed = { ...executions[0], step_id: "step-2", status: "failed" };
    rerender({ ...live, executionsByStep: new Map([["step-2", failed]]) });
    expect(outside()).toEqual([true, true, false]);
    expect(result.current[0].position).toBe(position);
    expect(loadNodePositionsMock).not.toHaveBeenCalled();
  });

  test("uses the latest node size after a resize", () => {
    const visibleSteps: Step[] = [
      { id: "step-1", name: "Step 1", type: "service", attributes: {} },
    ];
    const { result, rerender } = renderHook(
      (state: FlowContext["state"]) =>
        useNodeCalculation({ visibleSteps, flowData: { ...flowData, state } }),
      { initialProps: {} }
    );
    expect(result.current[0].measured).toBeUndefined();
    const position = result.current[0].position;

    const measured = { width: 256, height: 100 };
    mockGetInternalNode.mockImplementation(
      (id) => id === "step-1" && { measured }
    );
    rerender({ value: [{ step: "step-1", value: 1 }] });
    expect(result.current[0].measured).toBe(measured);

    const resized = { width: 180, height: 64 };
    mockGetInternalNode.mockReturnValue({ measured: resized });
    rerender({ value: [{ step: "step-1", value: 2 }] });
    expect(result.current[0].measured).toBe(resized);
    expect(result.current[0].position).toBe(position);
  });

  test("stacks nodes within the same level", () => {
    const REQUIRED_COUNT = 1;
    const OUTPUT_COUNT = 2;
    const HALF = 0.5;
    const steps: Step[] = [
      {
        id: "step-1",
        name: "Step 1",
        type: "service",
        attributes: { input: { role: AttributeRole.Required } },
      },
      {
        id: "step-2",
        name: "Step 2",
        type: "service",
        attributes: {
          outputA: { role: AttributeRole.Output },
          outputB: { role: AttributeRole.Output },
        },
      },
    ];

    const { result } = renderHook(() =>
      useNodeCalculation({ visibleSteps: steps })
    );

    const firstHeight =
      STEP_LAYOUT.WIDGET_BASE_HEIGHT + sectionHeightFor(REQUIRED_COUNT);
    const secondHeight =
      STEP_LAYOUT.WIDGET_BASE_HEIGHT + sectionHeightFor(OUTPUT_COUNT);
    const rowOffset = (STEP_LAYOUT.VERTICAL_SPACING + firstHeight) * HALF;
    const rowOffsetSecond =
      (STEP_LAYOUT.VERTICAL_SPACING + secondHeight) * HALF;

    expect(result.current[0].position).toEqual({
      x: 0,
      y: STEP_LAYOUT.VERTICAL_OFFSET - rowOffset,
    });
    expect(result.current[1].position).toEqual({
      x: 0,
      y: STEP_LAYOUT.VERTICAL_OFFSET + rowOffsetSecond,
    });
  });
});
