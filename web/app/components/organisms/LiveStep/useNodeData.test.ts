import { renderHook } from "@testing-library/react";
import { useNodeData } from "./useNodeData";
import { AttributeRole, ExecutionResult } from "@/app/api";

describe("useNodeData", () => {
  const mockStep = {
    id: "step-1",
    name: "Test Step",
    type: "service" as const,
    attributes: {
      input1: {
        role: AttributeRole.Required,
        description: "",
      },
      output1: {
        role: AttributeRole.Output,
        description: "",
      },
    },
  };

  const mockExecution: ExecutionResult = {
    step_id: "step-1",
    flow_id: "flow-1",
    status: "completed",
    inputs: {},
    started_at: "2024-01-01T00:00:00Z",
    duration_ms: 100,
  };

  it("uses the execution selected for the node", () => {
    const { result } = renderHook(() =>
      useNodeData(mockStep, { execution: mockExecution })
    );
    expect(result.current.execution).toBe(mockExecution);
  });

  it.each([
    [["a"], "compensated"],
    [["b"], "compensate_failed"],
    [["b", "a"], "compensate_failed"],
    [["b", "c"], "compensating"],
    [["other"], undefined],
  ] as const)("shows the compensation of sources %j", (steps, expected) => {
    const step = {
      ...mockStep,
      attributes: {
        input1: {
          role: AttributeRole.Required,
          required: { mapping: { name: "mapped" } },
        },
      },
    };
    const { result } = renderHook(() =>
      useNodeData(step, {
        execution: {
          ...mockExecution,
          inputs: { mapped: 1 },
          sources: { input1: { type: "step", steps: [...steps] } },
        },
        compensationByStep: new Map([
          ["a", "compensated"],
          ["b", "compensate_failed"],
          ["c", "compensating"],
        ]),
      })
    );
    expect(result.current.compensationByAttribute.get("input1")).toBe(expected);
  });

  it("keeps late output unpublished after compensation", () => {
    const { result } = renderHook(() =>
      useNodeData(mockStep, {
        execution: { ...mockExecution, outputs: { output1: "late" } },
        compensationByStep: new Map([[mockStep.id, "compensated"]]),
      })
    );
    expect(result.current.compensationByAttribute.has("output1")).toBe(false);
  });

  it("marks a published output during compensation", () => {
    const { result } = renderHook(() =>
      useNodeData(mockStep, {
        execution: mockExecution,
        provenance: new Map([["output1", new Set(["other", mockStep.id])]]),
        compensationByStep: new Map([[mockStep.id, "compensating"]]),
      })
    );
    expect(result.current.compensationByAttribute.get("output1")).toBe(
      "compensating"
    );
  });

  it.each([
    ["default", true],
    ["init", false],
    ["step", false],
  ] as const)(
    "shows whether an input from %s used its default",
    (type, expected) => {
      const step = {
        ...mockStep,
        attributes: {
          input1: {
            role: AttributeRole.Optional,
            optional: { default: "1", mapping: { name: "mapped" } },
          },
        },
      };
      const { result } = renderHook(() =>
        useNodeData(step, {
          execution: {
            ...mockExecution,
            inputs: { mapped: 1 },
            sources: { input1: { type } },
          },
        })
      );
      expect(result.current.defaulted.has("input1")).toBe(expected);
    }
  );

  it("creates a Set from resolved attributes", () => {
    const resolved = ["input1", "input2"];

    const { result } = renderHook(() =>
      useNodeData(mockStep as any, { resolvedAttributes: resolved })
    );

    expect(result.current.resolved).toBeInstanceOf(Set);
    expect(result.current.resolved.has("input1")).toBe(true);
    expect(result.current.resolved.has("input2")).toBe(true);
  });

  it("treats inputs as satisfied after the step starts", () => {
    const { result } = renderHook(() =>
      useNodeData(mockStep as any, {
        execution: { ...mockExecution, inputs: { input1: "value" } },
      })
    );

    expect(result.current.satisfied).toBeInstanceOf(Set);
    expect(result.current.satisfied.has("input1")).toBe(true);
    expect(result.current.satisfied.has("output1")).toBe(false);
  });

  it("does not satisfy inputs from resolved attributes alone", () => {
    const { result } = renderHook(() =>
      useNodeData(mockStep as any, { resolvedAttributes: ["input1"] })
    );

    expect(result.current.resolved.has("input1")).toBe(true);
    expect(result.current.satisfied.has("input1")).toBe(false);
  });

  it("excludes unsatisfied attributes for skipped steps", () => {
    const { result } = renderHook(() =>
      useNodeData(mockStep as any, {
        execution: {
          ...mockExecution,
          status: "skipped",
          unsatisfied: ["input1"],
        },
      })
    );

    expect(result.current.satisfied.has("input1")).toBe(false);
  });

  it("does not satisfy skipped inputs unless they are present in execution inputs", () => {
    const { result } = renderHook(() =>
      useNodeData(mockStep as any, {
        execution: {
          ...mockExecution,
          status: "skipped",
        },
      })
    );

    expect(result.current.satisfied.has("input1")).toBe(false);
  });

  it("returns all required data structures", () => {
    const { result } = renderHook(() => useNodeData(mockStep as any, {}));

    expect(result.current).toHaveProperty("execution");
    expect(result.current).toHaveProperty("resolved");
    expect(result.current).toHaveProperty("satisfied");
  });

  it("memoizes resolved set", () => {
    const resolved = ["input1"];
    const { result, rerender } = renderHook(
      ({ resolved: r }) =>
        useNodeData(mockStep as any, { resolvedAttributes: r }),
      { initialProps: { resolved } }
    );

    const firstResolved = result.current.resolved;

    rerender({ resolved });

    expect(result.current.resolved).toBe(firstResolved);
  });

  it("updates resolved set when it changes", () => {
    const { result, rerender } = renderHook(
      ({ resolved }) =>
        useNodeData(mockStep as any, { resolvedAttributes: resolved }),
      { initialProps: { resolved: ["input1"] } }
    );

    expect(result.current.resolved.has("input1")).toBe(true);

    rerender({ resolved: ["input2"] });

    expect(result.current.resolved.has("input1")).toBe(false);
    expect(result.current.resolved.has("input2")).toBe(true);
  });

  it("handles missing execution and resolvedAttributes", () => {
    const { result } = renderHook(() => useNodeData(mockStep as any));

    expect(result.current.execution).toBeUndefined();
    expect(result.current.resolved).toBeInstanceOf(Set);
    expect(result.current.resolved.size).toBe(0);
    expect(result.current.satisfied).toBeInstanceOf(Set);
  });

  it("handles null flow data with attributes", () => {
    const { result } = renderHook(() => useNodeData(mockStep as any));

    expect(result.current.compensationByAttribute.size).toBe(0);
    expect(result.current.satisfied.size).toBeGreaterThanOrEqual(0);
  });

  it("marks every input attribute satisfied for a started step", () => {
    const stepWithMultipleAttrs = {
      ...mockStep,
      attributes: {
        input1: {
          role: AttributeRole.Required,
          description: "",
        },
        input2: {
          role: AttributeRole.Required,
          description: "",
        },
        optional1: {
          role: AttributeRole.Optional,
          description: "",
        },
      },
    };

    const { result } = renderHook(() =>
      useNodeData(stepWithMultipleAttrs as any, {
        execution: {
          ...mockExecution,
          inputs: {
            input1: "value1",
            input2: "value2",
            optional1: "optional",
          },
        },
      })
    );

    expect(result.current.satisfied.has("input1")).toBe(true);
    expect(result.current.satisfied.has("input2")).toBe(true);
    expect(result.current.satisfied.has("optional1")).toBe(true);
  });

  const match = { language: "ale", source: "true" };

  const finished = (second: number, status = "completed", outputs = {}) => ({
    status,
    outputs,
    completed_at: `2024-01-01T00:00:0${second}Z`,
  });

  const settledInputs = (
    attributes: Record<string, any>,
    providers: Record<string, string[]>,
    executions: Record<string, any>,
    state: Record<string, any[]> = {},
    init: Record<string, any[]> | null = null
  ) => {
    const flowData = {
      state,
      plan: {
        init,
        attributes: Object.fromEntries(
          Object.entries(providers).map(([name, ids]) => [
            name,
            { providers: ids },
          ])
        ),
      },
    } as any;
    const executionsByStep = new Map(Object.entries(executions));
    const { result } = renderHook(() =>
      useNodeData({ ...mockStep, attributes } as any, {
        execution: { ...mockExecution, status: "pending" },
        executionsByStep,
        flowData,
      })
    );
    return [...result.current.satisfied].sort();
  };

  const required = (collect?: string, extra = {}) => ({
    role: AttributeRole.Required,
    required: { collect },
    ...extra,
  });
  const optional = (collect?: string, extra = {}, deadline = 0) => ({
    role: AttributeRole.Optional,
    optional: { collect, deadline },
    ...extra,
  });

  it.each([
    ["first", required(), true],
    ["first with match", required("first", { match }), false],
    ["last", required("last"), false],
    ["any", required("any"), false],
  ])("handles %s while a producer runs", (_, spec, expected) => {
    const settled = settledInputs(
      { input: spec },
      { input: ["a", "b"] },
      { a: finished(1, "completed", { input: 1 }), b: { status: "active" } },
      { input: [{ value: 1, step: "a" }] }
    );
    expect(settled).toEqual(expected ? ["input"] : []);
  });

  it.each([
    ["first with match", required("first", { match }), true],
    ["last", required("last"), true],
    ["some", required("some"), true],
    ["any with match", required("any", { match }), true],
    ["all with a failed producer", required("all"), false],
  ])("handles %s once producers finish", (_, spec, expected) => {
    const settled = settledInputs(
      { input: spec },
      { input: ["a", "b"] },
      { a: finished(1, "completed", { input: 1 }), b: finished(2, "failed") },
      { input: [{ value: 1, step: "a" }] }
    );
    expect(settled).toEqual(expected ? ["input"] : []);
  });

  it("settles lists that end up empty", () => {
    const attributes = {
      first: required(),
      last: required("last"),
      all: required("all"),
      any: required("any"),
    };
    const ids = Object.fromEntries(
      Object.keys(attributes).map((name) => [name, ["a"]])
    );
    const executions = { a: finished(1, "skipped") };

    expect(settledInputs(attributes, ids, executions)).toEqual(["any"]);
    expect(
      settledInputs(
        attributes,
        {},
        {},
        {},
        {
          first: [],
          last: [],
          all: [],
          any: [],
        }
      )
    ).toEqual(["all", "any"]);
  });

  it.each([
    [
      "before required inputs are ready",
      optional(),
      1,
      { status: "active" },
      true,
    ],
    ["before the anchor", optional(), 1, finished(3), true],
    ["after the anchor", optional(), 5, finished(3), false],
    ["inside the deadline", optional("first", {}, 4000), 5, finished(3), true],
    ["with a match rule", optional("first", { match }), 1, finished(3), false],
    ["for last", optional("last"), 1, finished(3), true],
    ["for any with match", optional("any", { match }), 1, finished(3), true],
  ])("handles an optional value %s", (_, spec, second, producer, expected) => {
    const settled = settledInputs(
      { need: required(), extra: spec },
      { need: ["a"], extra: ["b"] },
      { a: producer, b: finished(second, "completed", { extra: 1 }) },
      {
        extra: [{ value: 1, step: "b" }],
        need: producer.status === "completed" ? [{ value: 1, step: "a" }] : [],
      }
    );
    expect(settled.includes("extra")).toBe(expected);
  });
});
