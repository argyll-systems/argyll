import { act, renderHook, waitFor } from "@testing-library/react";
import { useFlowCreation } from "./useFlowCreation";
import { api, Step, ExecutionPlan } from "@/app/api";
import { snapshotFlowPositions } from "@/utils/nodePositioning";

const mockNavigate = jest.fn();

jest.mock("react-router-dom", () => ({
  ...jest.requireActual("react-router-dom"),
  useNavigate: () => mockNavigate,
}));

const mockSteps: Step[] = [
  {
    id: "goal",
    name: "Goal Step",
    type: "script",
    attributes: {},
    script: { language: "lua", source: "" },
  },
];

const loadFlows = jest.fn().mockResolvedValue(undefined);
const addFlow = jest.fn();
const removeFlow = jest.fn();

jest.mock("@/app/store/flowStore", () => ({
  useSteps: jest.fn(() => mockSteps),
  useLoadFlows: jest.fn(() => loadFlows),
  useAddFlow: jest.fn(() => addFlow),
  useRemoveFlow: jest.fn(() => removeFlow),
}));

let goalIds: string[][] = [];
const uiState = {
  previewPlan: null as ExecutionPlan | null,
  flowInit: {},
  updatePreviewPlan: jest.fn().mockResolvedValue(undefined),
  clearPreviewPlan: jest.fn(),
  get goalSteps() {
    return goalIds;
  },
  setGoalSteps: jest.fn((ids: string[][]) => {
    goalIds = ids;
  }),
  setFlowInit: jest.fn(),
};

jest.mock("@/app/contexts/UIContext", () => ({
  useUI: () => uiState,
  UIProvider: ({ children }: { children: React.ReactNode }) => <>{children}</>,
}));

jest.mock("@/app/api", () => ({
  api: {
    startFlow: jest.fn().mockResolvedValue(undefined),
  },
}));

jest.mock("@/utils/nodePositioning", () => ({
  snapshotFlowPositions: jest.fn(),
}));

describe("useFlowCreation", () => {
  beforeEach(() => {
    jest.clearAllMocks();
    goalIds = [];
    uiState.previewPlan = null;
  });

  test("handles step change and sets derived flow id", async () => {
    const { result, rerender } = renderHook(() => useFlowCreation());

    await act(async () => {
      result.current.handleStepChange([["goal"]]);
    });

    expect(uiState.setGoalSteps).toHaveBeenCalledWith([["goal"]]);
    rerender();
    expect(uiState.updatePreviewPlan).toHaveBeenCalledTimes(1);
    expect(result.current.newID).toMatch(/goal-step-/);
  });

  test("uses the diagram preview without a second request or overwriting edits", () => {
    const { result, rerender } = renderHook(() => useFlowCreation());
    act(() => result.current.setInitialState('{"amount":[5]}'));
    goalIds = [["goal"]];
    uiState.previewPlan = {
      init: {},
      goals: { steps: ["goal"] },
      required: ["amount", "customer"],
      steps: {},
      attributes: {},
    };
    rerender();
    expect(JSON.parse(result.current.initialState)).toEqual({
      amount: [5],
      customer: "",
    });
    expect(result.current.newID).toMatch(/^goal-step-/);
    expect(uiState.updatePreviewPlan).not.toHaveBeenCalled();
  });

  test("keeps an explicitly generated ID until the goal changes", () => {
    goalIds = [["goal"]];
    const { result } = renderHook(() => useFlowCreation());
    act(() => result.current.setIDManuallyEdited(true));
    act(() => {
      result.current.setNewID("flow-1234");
      result.current.setIDManuallyEdited(false);
    });
    expect(result.current.newID).toBe("flow-1234");
  });

  test("a late preview leaves incomplete JSON intact", () => {
    const { result, rerender } = renderHook(() => useFlowCreation());
    const draft = '{"amount":[';
    act(() => result.current.setInitialState(draft));
    uiState.previewPlan = {
      init: {},
      goals: { steps: ["goal"] },
      required: ["amount"],
      steps: {},
      attributes: {},
    };
    rerender();
    expect(result.current.initialState).toBe(draft);
  });

  test("handles empty step change and clears preview", async () => {
    const { result } = renderHook(() => useFlowCreation());

    await act(async () => {
      result.current.handleStepChange([]);
    });

    expect(uiState.clearPreviewPlan).toHaveBeenCalled();
    expect(uiState.setGoalSteps).toHaveBeenCalledWith([]);
  });

  test("creates flow successfully and reloads flows", async () => {
    const { result } = renderHook(() => useFlowCreation());
    await act(async () => {
      await result.current.handleStepChange([["goal"]]);
    });
    await act(async () => {
      result.current.setIDManuallyEdited(true);
      result.current.setNewID("flow-1");
    });

    await act(async () => {
      result.current.handleCreateFlow();
    });

    expect(snapshotFlowPositions).toHaveBeenCalledWith("flow-1", {
      type: "overview",
    });
    expect(addFlow).toHaveBeenCalled();
    expect(api.startFlow).toHaveBeenCalledWith(
      expect.objectContaining({ goalSteps: [["goal"]] })
    );
    expect(loadFlows).toHaveBeenCalled();
    expect(mockNavigate).toHaveBeenCalledWith("/flow/flow-1");
    expect(uiState.clearPreviewPlan).toHaveBeenCalled();
  });

  test("preserves empty init sets and omits blank fields", async () => {
    const { result } = renderHook(() => useFlowCreation());
    await act(async () => {
      await result.current.handleStepChange([["goal"]]);
    });
    await act(async () => {
      result.current.setIDManuallyEdited(true);
      result.current.setNewID("flow-1");
      result.current.setInitialState(
        '{"empty":[],"blank":"","filled":["a"],"emptyString":[""]}'
      );
    });

    await waitFor(
      () =>
        expect(uiState.setFlowInit).toHaveBeenCalledWith({
          empty: [],
          filled: ["a"],
          emptyString: [""],
        }),
      { timeout: 2000 }
    );

    await act(async () => {
      result.current.handleCreateFlow();
    });

    expect(api.startFlow).toHaveBeenCalledWith(
      expect.objectContaining({
        initialState: { empty: [], filled: ["a"], emptyString: [""] },
      })
    );
  });

  test("removes optimistic flow on create error", async () => {
    (api.startFlow as jest.Mock).mockRejectedValueOnce(new Error("boom"));
    const { result } = renderHook(() => useFlowCreation());
    await act(async () => {
      await result.current.handleStepChange([["goal"]]);
    });
    await act(async () => {
      result.current.setIDManuallyEdited(true);
      result.current.setNewID("flow-err");
    });

    await act(async () => {
      result.current.handleCreateFlow();
    });

    expect(removeFlow).toHaveBeenCalledWith("flow-err");
    expect(mockNavigate).toHaveBeenCalledWith("/");
  });
});
