import { renderHook } from "@testing-library/react";
import { useNodeCalculation } from "./useNodeCalculation";
import { AttributeRole, FlowContext, Step } from "@/app/api";
import { STEP_LAYOUT } from "@/constants/layout";
import { loadNodePositions } from "@/utils/nodePositioning";

jest.mock("@/utils/nodePositioning", () => ({
  loadNodePositions: jest.fn(),
}));

describe("useNodeCalculation", () => {
  const loadNodePositionsMock = loadNodePositions as jest.Mock;
  const savedPositionX = 10;
  const savedPositionY = 20;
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
  const resolvedAttributes = ["data"];
  const diagramContainerRef = { current: null };

  const sectionHeightFor = (count: number) => {
    if (count === 0) return 0;
    return STEP_LAYOUT.SECTION_HEIGHT + count * STEP_LAYOUT.ARG_LINE_HEIGHT;
  };

  beforeEach(() => {
    jest.clearAllMocks();
    loadNodePositionsMock.mockReturnValue({});
  });

  test("uses saved positions when available", () => {
    const savedPosition = { x: savedPositionX, y: savedPositionY };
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
        executions,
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
    expect(second.data.executionsByStep).toEqual(
      new Map([[executions[0].step_id, executions[0]]])
    );
    expect(second.data.compensationByStep).toBe(first.data.compensationByStep);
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
    const outside = (execs: any[]) => {
      const { result } = renderHook(() =>
        useNodeCalculation({
          visibleSteps: steps,
          flowData: fallbackFlow,
          executions: execs,
        })
      );
      return result.current.map((node) => node.data.isOutsideGoalScope);
    };

    expect(outside([])).toEqual([false, false, true]);
    expect(outside([{ step_id: "step-2", status: "failed" }])).toEqual([
      true,
      true,
      false,
    ]);
  });

  test("shares all Producers across nodes and refreshes when Flow state changes", () => {
    const visibleSteps: Step[] = ["a", "b"].map((id) => ({
      id,
      name: id,
      type: "service",
      attributes: { stock: { role: AttributeRole.Output } },
    }));
    const initialState = {
      stock: [
        { step: "a", value: 1 },
        { step: "b", value: 2 },
      ],
    };
    const { result, rerender } = renderHook(
      (state: FlowContext["state"]) =>
        useNodeCalculation({ visibleSteps, flowData: { ...flowData, state } }),
      { initialProps: initialState }
    );
    const provenance = result.current[0].data.provenance;
    expect(provenance).toEqual(new Map([["stock", new Set(["a", "b"])]]));
    expect(result.current[1].data.provenance).toBe(provenance);
    rerender(initialState);
    expect(result.current[0].data.provenance).toBe(provenance);
    rerender({});
    expect(result.current[0].data.provenance).toEqual(new Map());
  });

  test("shares compensation status until executions change", () => {
    const visibleSteps: Step[] = ["stock", "notify"].map((id) => ({
      id,
      name: id,
      type: "service",
      attributes: {},
    }));
    const stock = {
      step_id: "stock",
      flow_id: "flow-1",
      inputs: {},
      started_at: "",
      status: "completed" as const,
      work_items: {
        w: {
          token: "w",
          inputs: {},
          retry_count: 0,
          status: "compensated" as const,
        },
      },
    };
    const { result, rerender } = renderHook(
      (items) =>
        useNodeCalculation({ visibleSteps, executions: items, flowData }),
      { initialProps: [stock] }
    );
    const statuses = result.current[0].data.compensationByStep;
    expect(statuses).toEqual(new Map([["stock", "compensated"]]));
    expect(result.current[1].data.compensationByStep).toBe(statuses);
    rerender([]);
    expect(result.current[0].data.compensationByStep).toEqual(new Map());
  });

  test("stacks nodes within the same level", () => {
    const requiredCount = 1;
    const outputCount = 2;
    const half = 0.5;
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
      STEP_LAYOUT.WIDGET_BASE_HEIGHT + sectionHeightFor(requiredCount);
    const secondHeight =
      STEP_LAYOUT.WIDGET_BASE_HEIGHT + sectionHeightFor(outputCount);
    const rowOffset = (STEP_LAYOUT.VERTICAL_SPACING + firstHeight) * half;
    const rowOffsetSecond =
      (STEP_LAYOUT.VERTICAL_SPACING + secondHeight) * half;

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
