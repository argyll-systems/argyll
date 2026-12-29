import { renderHook } from "@testing-library/react";
import type { ExecutionResult, FlowContext } from "@/app/api";
import { useLiveState } from "./useLiveState";

interface LiveStateProps {
  executions: ExecutionResult[];
  flowState?: FlowContext["state"];
}

describe("useLiveState", () => {
  const stock: ExecutionResult = {
    step_id: "stock",
    flow_id: "flow-1",
    inputs: {},
    started_at: "",
    status: "completed",
    work_items: {
      w: { token: "w", inputs: {}, retry_count: 0, status: "compensated" },
    },
  };
  const notify: ExecutionResult = {
    step_id: "notify",
    flow_id: "flow-1",
    inputs: {},
    started_at: "",
    status: "active",
  };
  const executions = [stock, notify];
  const flowState = {
    stock: [
      { step: "a", value: 1 },
      { step: "b", value: 2 },
    ],
  };

  const render = (initialProps: LiveStateProps) =>
    renderHook(
      (props: LiveStateProps) =>
        useLiveState(props.executions, props.flowState),
      {
        initialProps,
      }
    );

  test("indexes executions, compensation and Producers", () => {
    const { result } = render({ executions, flowState });

    expect(result.current).toEqual({
      executionsByStep: new Map([
        ["stock", stock],
        ["notify", notify],
      ]),
      compensationByStep: new Map([["stock", "compensated"]]),
      provenance: new Map([["stock", new Set(["a", "b"])]]),
    });
  });

  test("refreshes only what changed", () => {
    const { result, rerender } = render({ executions, flowState });
    const first = result.current;

    rerender({ executions, flowState });
    expect(result.current).toBe(first);

    rerender({ executions, flowState: undefined });
    expect(result.current.provenance).toEqual(new Map());
    expect(result.current.compensationByStep).toBe(first.compensationByStep);

    rerender({ executions: [], flowState: undefined });
    expect(result.current.executionsByStep).toEqual(new Map());
    expect(result.current.compensationByStep).toEqual(new Map());
  });
});
