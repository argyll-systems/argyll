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

  const flowData = {
    id: "flow-1",
    status: "failed" as const,
    started_at: mockExecution.started_at,
    state: {
      input1: [
        { step: "a", value: 1 },
        { step: "b", value: 2 },
      ],
    },
  };

  it.each([
    ["first", 1, "compensated"],
    ["last", 2, "compensate_failed"],
    ["some", [1, 2], "compensate_failed"],
    ["all", [1, 2], "compensate_failed"],
    ["some", [1], "compensated"],
    ["some", [1, 3], undefined],
    ["none", undefined, undefined],
  ] as const)(
    "uses the selected providers for %s",
    (collect, input, expected) => {
      const step = {
        ...mockStep,
        attributes: {
          input1: {
            role: AttributeRole.Required,
            required: { collect, mapping: { name: "mapped" } },
          },
        },
      };
      const { result } = renderHook(() =>
        useNodeData(step, {
          flowData,
          execution: { ...mockExecution, inputs: { mapped: input } },
          compensationByStep: new Map([
            ["a", "compensated"],
            ["b", "compensate_failed"],
          ]),
        })
      );
      expect(result.current.compensationByAttribute.get("input1")).toBe(
        expected
      );
    }
  );

  it.each([
    ["first", false, "compensated"],
    ["last", false, "compensate_failed"],
    ["all", false, "compensate_failed"],
    ["some", true, undefined],
  ] as const)(
    "handles a Selector with %s collection",
    (collect, hasMatch, expected) => {
      const selector = { language: "argyll", source: "value" };
      const step = {
        ...mockStep,
        attributes: {
          input1: {
            role: AttributeRole.Required,
            required: { collect, mapping: { selector } },
            match: hasMatch ? selector : undefined,
          },
        },
      };
      const { result } = renderHook(() =>
        useNodeData(step, {
          flowData,
          execution: { ...mockExecution, inputs: { input1: "transformed" } },
          compensationByStep: new Map([
            ["a", "compensated"],
            ["b", "compensate_failed"],
          ]),
        })
      );
      expect(result.current.compensationByAttribute.get("input1")).toBe(
        expected
      );
    }
  );

  it("keeps late output unpublished after compensation", () => {
    const { result } = renderHook(() =>
      useNodeData(mockStep, {
        flowData,
        execution: { ...mockExecution, outputs: { output1: "late" } },
        compensationByStep: new Map([[mockStep.id, "compensated"]]),
      })
    );
    expect(result.current.compensationByAttribute.has("output1")).toBe(false);
  });

  it("marks a published output during compensation", () => {
    const { result } = renderHook(() =>
      useNodeData(mockStep, {
        flowData: {
          ...flowData,
          state: { output1: [{ step: mockStep.id, value: "stock" }] },
        },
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
    ["a finished Producer", { start_seq: 10, completion_seq: 12 }, 9, true],
    ["a late Producer", { start_seq: 10, completion_seq: 12 }, 11, false],
    ["an unfinished Producer", { start_seq: 10 }, undefined, false],
    [
      "a finished Producer without a start",
      { start_seq: 0, completion_seq: 12 },
      11,
      true,
    ],
    [
      "a late Producer without a start",
      { start_seq: 0, completion_seq: 12 },
      13,
      false,
    ],
  ])(
    "checks compensation of a mapped input from %s",
    (_, positions, completion_seq, isSource) => {
      const step = {
        ...mockStep,
        attributes: {
          input1: {
            role: AttributeRole.Optional,
            optional: {
              default: "1",
              deadline: 1000,
              mapping: { name: "mapped" },
            },
          },
        },
      };
      const { result } = renderHook(() =>
        useNodeData(step, {
          flowData: {
            ...flowData,
            state: { input1: [{ step: "a", value: 1 }] },
          },
          execution: { ...mockExecution, ...positions, inputs: { mapped: 1 } },
          executionsByStep: new Map([
            ["a", { ...mockExecution, step_id: "a", completion_seq }],
          ]),
          compensationByStep: new Map([["a", "compensated"]]),
        })
      );
      expect(result.current.compensationByAttribute.has("input1")).toBe(
        isSource
      );
      expect(result.current.defaulted.has("input1")).toBe(!isSource);
    }
  );

  const selector = { language: "argyll", source: "value" };
  it.each([
    ["no value", { default: "1" }, 1, [], true],
    ["a late equal value", { default: "1" }, 1, [{ value: 1, seq: 11 }], true],
    ["a rejected value", { default: "1" }, 1, [{ value: 2, seq: 9 }], true],
    ["an equal value", { default: "1" }, 1, [{ value: 1, seq: 9 }], false],
    ["an initial value", { default: "1" }, 1, [{ value: 1 }], false],
    ["no default", {}, 1, [], false],
    [
      "a Selector without values",
      { default: "1", mapping: { selector } },
      "mapped",
      [],
      true,
    ],
    [
      "a Selector with a value",
      { default: "1", mapping: { selector } },
      "mapped",
      [{ value: 2, seq: 9 }],
      false,
    ],
    [
      "a fallback list",
      { default: "[]", collect: "all" as const },
      [],
      [{ value: 2, seq: 9 }],
      true,
    ],
    [
      "a collected list",
      { default: "[]", collect: "all" as const },
      [2],
      [{ value: 2, seq: 9 }],
      false,
    ],
  ])(
    "derives whether %s used the default",
    (_, optional, input, values, expected) => {
      const step = {
        ...mockStep,
        attributes: {
          input1: {
            role: AttributeRole.Optional,
            optional: { ...optional, deadline: 1000 },
          },
        },
      };
      const { result } = renderHook(() =>
        useNodeData(step, {
          flowData: {
            ...flowData,
            state: {
              input1: values.map(({ value, seq }) => ({
                value,
                step: seq ? "a" : undefined,
              })),
            },
          },
          executionsByStep: new Map(
            values.map(({ seq }) => [
              "a",
              { ...mockExecution, step_id: "a", completion_seq: seq },
            ])
          ),
          execution: {
            ...mockExecution,
            start_seq: 10,
            inputs: { input1: input },
          },
        })
      );
      expect(result.current.defaulted.has("input1")).toBe(expected);
    }
  );

  it.each([
    ["first", "x", 4, false],
    ["first", "x", 5, false],
    ["first", "x", 6, true],
    ["last", "y", 7, false],
    ["last", "y", 9, true],
    ["none", undefined, 7, false],
    ["none", undefined, 9, true],
    [undefined, undefined, 4, true],
  ] as const)(
    "accepts optional values until required %s input %s is ready, produced at %i",
    (collect, input, producedAt, expected) => {
      const optionalSpec = {
        role: AttributeRole.Optional,
        optional: { default: "1", mapping: { selector } },
      };
      const requiredSpec = {
        role: AttributeRole.Required,
        required: { collect },
      };
      const finished = (step_id: string, completion_seq: number) =>
        [step_id, { ...mockExecution, step_id, completion_seq }] as const;
      const step = {
        ...mockStep,
        attributes: {
          input1: optionalSpec,
          ...(collect && { gate: requiredSpec }),
        },
      };
      const { result } = renderHook(() =>
        useNodeData(step, {
          flowData: {
            ...flowData,
            plan: {
              init: {},
              goals: { steps: [step.id] },
              required: [],
              steps: {},
              attributes: { gate: { providers: ["b", "c"], consumers: [] } },
            },
            state: {
              input1: [{ step: "a", value: 1 }],
              gate:
                collect === "none"
                  ? []
                  : [
                      { step: "b", value: "x" },
                      { step: "c", value: "y" },
                    ],
            },
          },
          execution: {
            ...mockExecution,
            start_seq: 10,
            inputs: { input1: "mapped", gate: input },
          },
          executionsByStep: new Map([
            finished("a", producedAt),
            finished("b", 5),
            finished("c", 8),
          ]),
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
});
