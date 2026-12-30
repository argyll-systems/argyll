import { renderHook } from "@testing-library/react";
import { useEdgeCalculation } from "./useEdgeCalculation";
import { useLiveState } from "./useLiveState";
import type {
  ExecutionResult,
  FlowContext,
  InputSource,
  Step,
  StepStatus,
  WorkStatus,
} from "@/app/api";
import { AttributeRole } from "@/app/api";
import * as graph from "@/utils/stepDependencyGraph";
import {
  ANIMATED_EDGE_CLASS,
  EDGE_COLORS,
  STEP_LAYOUT,
} from "@/constants/layout";

describe("useEdgeCalculation", () => {
  const createStep = (
    id: string,
    requiredInputs: string[],
    optionalInputs: string[],
    outputs: string[]
  ): Step => {
    const attributes: Record<string, any> = {};
    requiredInputs.forEach((name) => {
      attributes[name] = {
        role: AttributeRole.Required,
      };
    });
    optionalInputs.forEach((name) => {
      attributes[name] = {
        role: AttributeRole.Optional,
      };
    });
    outputs.forEach((name) => {
      attributes[name] = {
        role: AttributeRole.Output,
      };
    });

    return {
      id,
      name: `Step ${id}`,
      type: "service",
      attributes,
    };
  };

  test("returns empty edges for empty steps", () => {
    const { result } = renderHook(() => useEdgeCalculation([]));

    expect(result.current).toEqual([]);
  });

  test("creates edge for required input dependency", () => {
    const step1 = createStep("step1", [], [], ["output1"]);
    const step2 = createStep("step2", ["output1"], [], []);

    const { result } = renderHook(() => useEdgeCalculation([step1, step2]));

    expect(result.current).toHaveLength(1);
    expect(result.current[0]).toMatchObject({
      id: "step1-step2-output1",
      source: "step1",
      target: "step2",
      sourceHandle: "output-output1",
      targetHandle: "input-required-output1",
      type: "smoothstep",
    });
    expect(result.current[0].markerEnd).toMatchObject({
      strokeWidth: STEP_LAYOUT.EDGE_MARKER_WIDTH,
    });
  });

  test("creates edge for optional input dependency", () => {
    const step1 = createStep("step1", [], [], ["output1"]);
    const step2 = createStep("step2", [], ["output1"], []);

    const { result } = renderHook(() => useEdgeCalculation([step1, step2]));

    expect(result.current).toHaveLength(1);
    expect(result.current[0]).toMatchObject({
      id: "step1-step2-output1",
      source: "step1",
      target: "step2",
      sourceHandle: "output-output1",
      targetHandle: "input-optional-output1",
    });
  });

  test("creates multiple edges for multiple dependencies", () => {
    const step1 = createStep("step1", [], [], ["out1", "out2"]);
    const step2 = createStep("step2", ["out1"], ["out2"], []);

    const { result } = renderHook(() => useEdgeCalculation([step1, step2]));

    expect(result.current).toHaveLength(2);
    expect(result.current[0].id).toBe("step1-step2-out1");
    expect(result.current[1].id).toBe("step1-step2-out2");
  });

  test("handles multiple steps with complex dependencies", () => {
    const step1 = createStep("step1", [], [], ["a"]);
    const step2 = createStep("step2", ["a"], [], ["b"]);
    const step3 = createStep("step3", ["b"], [], []);

    const { result } = renderHook(() =>
      useEdgeCalculation([step1, step2, step3])
    );

    expect(result.current).toHaveLength(2);
    expect(
      result.current.some((e) => e.source === "step1" && e.target === "step2")
    ).toBe(true);
    expect(
      result.current.some((e) => e.source === "step2" && e.target === "step3")
    ).toBe(true);
  });

  test("does not create edge to self", () => {
    const step1 = createStep("step1", ["output1"], [], ["output1"]);

    const { result } = renderHook(() => useEdgeCalculation([step1]));

    expect(result.current).toEqual([]);
  });

  test("draws optional edges with round dots", () => {
    const step1 = createStep("step1", [], [], ["out1"]);
    const step2 = createStep("step2", [], ["out1"], []);

    const { result } = renderHook(() => useEdgeCalculation([step1, step2]));

    expect(result.current[0].style).toMatchObject({
      strokeDasharray: "var(--edge-dot-pattern)",
      strokeLinecap: "round",
    });
  });

  test("keeps required edges solid at rest", () => {
    const step1 = createStep("step1", [], [], ["out1"]);
    const step2 = createStep("step2", ["out1"], [], []);

    const { result } = renderHook(() => useEdgeCalculation([step1, step2]));

    expect(result.current[0].style?.strokeDasharray).toBeUndefined();
  });

  test("grays out edges not in preview plan", () => {
    const step1 = createStep("step1", [], [], ["out1"]);
    const step2 = createStep("step2", ["out1"], [], []);
    const step3 = createStep("step3", [], [], ["out2"]);
    const step4 = createStep("step4", ["out2"], [], []);

    const previewStepIds = new Set(["step1", "step2"]);

    const { result } = renderHook(() =>
      useEdgeCalculation([step1, step2, step3, step4], previewStepIds)
    );

    const inPlanEdge = result.current.find((e) => e.source === "step1");
    const outOfPlanEdge = result.current.find((e) => e.source === "step3");

    expect(inPlanEdge?.style?.stroke).not.toContain("grayed");
    expect(outOfPlanEdge?.style?.stroke).toContain("grayed");
  });

  test("sets higher zIndex for edges in preview plan", () => {
    const step1 = createStep("step1", [], [], ["out1"]);
    const step2 = createStep("step2", ["out1"], [], []);

    const previewStepIds = new Set(["step1", "step2"]);

    const { result } = renderHook(() =>
      useEdgeCalculation([step1, step2], previewStepIds)
    );

    expect(result.current[0].zIndex).toBe(
      STEP_LAYOUT.EDGE_FOCUSED_Z_INDEX + STEP_LAYOUT.REQUIRED_EDGE_Z_OFFSET
    );
  });

  test("sets default zIndex for edges not in preview plan", () => {
    const step1 = createStep("step1", [], [], ["out1"]);
    const step2 = createStep("step2", ["out1"], [], []);

    const previewStepIds = new Set(["step1"]);

    const { result } = renderHook(() =>
      useEdgeCalculation([step1, step2], previewStepIds)
    );

    expect(result.current[0].zIndex).toBe(
      STEP_LAYOUT.EDGE_Z_INDEX + STEP_LAYOUT.REQUIRED_EDGE_Z_OFFSET
    );
  });

  test("keeps focused edges outside the preview still", () => {
    const step1 = createStep("step1", [], [], ["shared"]);
    const step2 = createStep("step2", ["shared"], [], []);
    const step3 = createStep("step3", [], [], ["other"]);

    const previewStepIds = new Set(["step2", "step3"]);

    const { result } = renderHook(() =>
      useEdgeCalculation([step1, step2, step3], previewStepIds, "shared")
    );

    expect(result.current).toHaveLength(1);
    expect(result.current[0].className).toBeUndefined();
  });

  test("animates focused edges that are inside the preview plan", () => {
    const step1 = createStep("step1", [], [], ["shared"]);
    const step2 = createStep("step2", ["shared"], [], []);

    const previewStepIds = new Set(["step1", "step2"]);

    const { result } = renderHook(() =>
      useEdgeCalculation([step1, step2], previewStepIds, "shared")
    );

    expect(result.current).toHaveLength(1);
    expect(result.current[0].className).toBe(ANIMATED_EDGE_CLASS);
  });

  test("keeps required edges above optional edges", () => {
    const producer = createStep("step1", [], [], ["shared"]);
    const requiredConsumer = createStep("step2", ["shared"], [], []);
    const optionalConsumer = createStep("step3", [], ["shared"], []);

    const { result } = renderHook(() =>
      useEdgeCalculation([producer, requiredConsumer, optionalConsumer])
    );

    const reqEdge = result.current.find((e) => e.target === "step2");
    const optEdge = result.current.find((e) => e.target === "step3");

    expect(reqEdge?.zIndex).toBeGreaterThan(optEdge?.zIndex ?? 0);
  });

  test("keeps every edge below step widgets", () => {
    const producer = createStep("step1", [], [], ["shared"]);
    const requiredConsumer = createStep("step2", ["shared"], [], []);
    const optionalConsumer = createStep("step3", [], ["shared"], []);
    const previewStepIds = new Set(["step1", "step2"]);

    const { result } = renderHook(() =>
      useEdgeCalculation(
        [producer, requiredConsumer, optionalConsumer],
        previewStepIds
      )
    );

    result.current.forEach((edge) => {
      expect(edge.zIndex ?? 0).toBeLessThan(0);
    });
  });

  test("handles steps with no dependencies", () => {
    const step1 = createStep("step1", [], [], []);
    const step2 = createStep("step2", [], [], []);

    const { result } = renderHook(() => useEdgeCalculation([step1, step2]));

    expect(result.current).toEqual([]);
  });

  test("handles multiple outputs to same input", () => {
    const step1 = createStep("step1", [], [], ["shared"]);
    const step2 = createStep("step2", [], [], ["shared"]);
    const step3 = createStep("step3", ["shared"], [], []);

    const { result } = renderHook(() =>
      useEdgeCalculation([step1, step2, step3])
    );

    expect(result.current).toHaveLength(2);
    expect(
      result.current.some((e) => e.source === "step1" && e.target === "step3")
    ).toBe(true);
    expect(
      result.current.some((e) => e.source === "step2" && e.target === "step3")
    ).toBe(true);
  });

  test("highlights focused edges without hiding others", () => {
    const step1 = createStep("step1", [], [], ["shared", "other"]);
    const step2 = createStep("step2", ["shared", "other"], [], []);

    const { result } = renderHook(() =>
      useEdgeCalculation([step1, step2], null, "shared")
    );

    const focusedEdge = result.current.find(
      (e) => e.id === "step1-step2-shared"
    );
    const dimmedEdge = result.current.find((e) => e.id === "step1-step2-other");

    expect(focusedEdge?.style?.stroke).toBe("var(--color-edge-required)");
    expect(focusedEdge?.style?.strokeWidth).toBe(STEP_LAYOUT.EDGE_WIDTH);
    expect(focusedEdge?.style?.strokeDasharray).toBeUndefined();
    expect(focusedEdge?.className).toBe(ANIMATED_EDGE_CLASS);
    expect(dimmedEdge?.style?.stroke).toBe("var(--color-edge-required)");
  });

  test("keeps normal styling when no edge matches", () => {
    const step1 = createStep("step1", [], [], ["shared"]);
    const step2 = createStep("step2", ["shared"], [], []);

    const { result } = renderHook(() =>
      useEdgeCalculation([step1, step2], null, "not_present")
    );

    expect(result.current).toHaveLength(1);
    expect(result.current[0].style?.stroke).toBe("var(--color-edge-required)");
  });

  describe("live edges", () => {
    const producer = createStep("step1", [], [], ["value"]);
    const consumer = createStep("step2", [], ["value"], []);
    const used: InputSource = { type: "step", steps: ["step1"] };
    const supplied = { value: [{ value: 1, step: "step1" }] };
    const FAILED = "var(--color-edge-optional-failed)";
    const UNSUPPLIED = "var(--color-edge-optional-unsupplied)";

    const execute = (
      step_id: string,
      status: StepStatus,
      extra: Partial<ExecutionResult> = {}
    ): ExecutionResult => ({
      step_id,
      flow_id: "flow",
      status,
      inputs: {},
      started_at: "",
      ...extra,
    });

    const withWork = (status: WorkStatus): Partial<ExecutionResult> => ({
      work_items: {
        item: { token: "item", status, inputs: {}, retry_count: 0 },
      },
    });

    const renderEdges = (
      steps: Step[],
      executions: ExecutionResult[],
      opts: { flowState?: FlowContext["state"]; scope?: Set<string> } = {}
    ) =>
      renderHook(() => {
        const live = useLiveState(executions, opts.flowState);
        return useEdgeCalculation(steps, opts.scope, null, live);
      }).result.current;

    test.each([
      ["succeeded", "used"],
      ["compensating", "compensated"],
      ["compensated", "compensated"],
      ["compensate_failed", "failed"],
    ] as const)("tints edges from a source with %s work", (work, tint) => {
      const required = createStep("step3", ["value"], [], []);
      const sources = { value: used };
      const executions = [
        execute("step1", "completed", withWork(work)),
        execute("step2", "active", { sources }),
        execute("step3", "active", { sources }),
      ];
      const edges = renderEdges([producer, consumer, required], executions);

      ["optional", "required"].forEach((kind, idx) => {
        const edge = edges[idx];
        const color = `var(--color-edge-${kind}-${tint})`;
        expect(edge.style?.stroke).toBe(color);
        expect(edge.markerEnd).toMatchObject({ color });
        expect(edge.className).toBeUndefined();
      });
    });

    test.each([
      ["active", ANIMATED_EDGE_CLASS],
      ["pending", undefined],
    ] as const)(
      "keeps normal colors while a %s producer is unsettled",
      (from, className) => {
        const required = createStep("step3", ["value"], [], []);
        const executions = [
          execute("step1", from),
          execute("step2", "pending"),
          execute("step3", "pending"),
        ];
        const edges = renderEdges([producer, consumer, required], executions);

        [EDGE_COLORS.OPTIONAL, EDGE_COLORS.REQUIRED].forEach((color, idx) => {
          expect(edges[idx].style?.stroke).toBe(color);
          expect(edges[idx].className).toBe(className);
        });
      }
    );

    test.each([
      ["completed", "pending", undefined, UNSUPPLIED],
      ["skipped", "pending", undefined, UNSUPPLIED],
      ["completed", "completed", "default", UNSUPPLIED],
      ["failed", "pending", undefined, FAILED],
      ["failed", "failed", undefined, FAILED],
      ["failed", "completed", undefined, FAILED],
      ["failed", "completed", "default", EDGE_COLORS.GRAYED],
      ["failed", "failed", "default", EDGE_COLORS.GRAYED],
      ["active", "active", "init", EDGE_COLORS.GRAYED],
    ] as const)(
      "colors a %s producer and %s consumer with source %s",
      (from, to, type, expected) => {
        const sources = type && { value: { type } };
        const executions = [
          execute("step1", from),
          execute("step2", to, { sources }),
        ];
        const [edge] = renderEdges([producer, consumer], executions);

        expect(edge.style?.stroke).toBe(expected);
        expect(edge.className).toBeUndefined();
      }
    );

    test.each(["completed", "skipped", "failed"] as const)(
      "tints a value supplied by a %s producer",
      (from) => {
        const executions = [
          execute("step1", from),
          execute("step2", "pending"),
        ];
        const [edge] = renderEdges([producer, consumer], executions, {
          flowState: supplied,
        });

        expect(edge.style?.stroke).toBe("var(--color-edge-optional-used)");
        expect(edge.className).toBeUndefined();
      }
    );

    test.each([
      ["completed", "pending", undefined],
      ["failed", "pending", undefined],
      ["completed", "completed", "default"],
    ] as const)(
      "marks a compensated %s producer and %s consumer with source %s",
      (from, to, type) => {
        const sources = type && { value: { type } };
        const executions = [
          execute("step1", from, withWork("compensated")),
          execute("step2", to, { sources }),
        ];
        const [edge] = renderEdges([producer, consumer], executions, {
          flowState: supplied,
        });

        expect(edge.style?.stroke).toBe(
          "var(--color-edge-optional-compensated)"
        );
        expect(edge.className).toBeUndefined();
      }
    );

    test.each([
      ["unused", ["step1", "step3"], EDGE_COLORS.GRAYED],
      ["unsupplied", ["step1"], UNSUPPLIED],
    ] as const)("keeps the source above %s edges", (_, suppliers, expected) => {
      const flowState = {
        value: suppliers.map((step) => ({ value: 1, step })),
      };
      const other = createStep("step3", [], [], ["value"]);
      const scope = new Set(["step1", "step2", "step3"]);
      const executions = [
        execute("step1", "completed"),
        execute("step2", "active", { sources: { value: used } }),
        execute("step3", "completed"),
      ];
      const [source, idle] = renderEdges(
        [producer, consumer, other],
        executions,
        { flowState, scope }
      );

      expect(idle.style?.stroke).toBe(expected);
      expect(source.zIndex).toBeGreaterThan(idle.zIndex ?? 0);
    });

    test.each(["compensating", "compensate_pending"] as const)(
      "shows failed compensation while another item is %s",
      (status) => {
        const item = { inputs: {}, retry_count: 0 };
        const [edge] = renderEdges(
          [producer, consumer],
          [
            execute("step1", "completed", {
              work_items: {
                a: { ...item, token: "a", status: "compensate_failed" },
                b: { ...item, token: "b", status },
              },
            }),
            execute("step2", "completed", { sources: { value: used } }),
          ]
        );
        expect(edge.style?.stroke).toBe(FAILED);
      }
    );

    test("keeps a used optional edge above an unused required edge", () => {
      const steps = [
        createStep("step1", [], [], ["value", "weight"]),
        createStep("step2", ["weight"], ["value"], []),
        createStep("step3", [], [], ["weight"]),
      ];
      const executions = [
        execute("step1", "completed"),
        execute("step2", "active", {
          sources: { value: used, weight: { type: "step", steps: ["step3"] } },
        }),
        execute("step3", "completed"),
      ];
      const [optional, required] = renderEdges(steps, executions, {
        scope: new Set(steps.map((step) => step.id)),
        flowState: {
          ...supplied,
          weight: [
            { step: "step3", value: 2 },
            { step: "step1", value: 1 },
          ],
        },
      });

      expect(optional.style?.stroke).toBe("var(--color-edge-optional-used)");
      expect(required.style?.stroke).toBe(EDGE_COLORS.GRAYED);
      expect(optional.zIndex).toBeGreaterThan(required.zIndex!);
    });

    test("reuses connections until the Steps change", () => {
      const build = jest.spyOn(graph, "buildOutputProducerMap");
      const steps = [producer, consumer];
      try {
        const { result, rerender } = renderHook(
          ({ steps, executions }) => {
            const live = useLiveState(executions);
            return useEdgeCalculation(steps, null, null, live);
          },
          { initialProps: { steps, executions: [execute("step1", "active")] } }
        );
        expect(result.current[0].className).toBe(ANIMATED_EDGE_CLASS);
        build.mockClear();

        const executions = [execute("step1", "failed")];
        rerender({ steps, executions });
        expect(result.current[0].style?.stroke).toBe(FAILED);
        expect(build).not.toHaveBeenCalled();

        rerender({ steps: [producer], executions });
        expect(result.current).toEqual([]);
      } finally {
        build.mockRestore();
      }
    });

    test("grays active edges outside the Goal scope", () => {
      const executions = [
        execute("step1", "active"),
        execute("step2", "pending"),
      ];
      const [edge] = renderEdges([producer, consumer], executions, {
        scope: new Set(["step1"]),
      });

      expect(edge.style?.stroke).toBe(EDGE_COLORS.GRAYED);
      expect(edge.className).toBeUndefined();
    });
  });
});
