import React from "react";
import { renderHook, act, fireEvent, waitFor } from "@testing-library/react";
import toast from "react-hot-toast";
import { ProblemError } from "@/app/api/client";
import { t } from "@/app/testUtils/i18n";
import { UIProvider, useUI } from "./UIContext";
import { api, ExecutionPlan } from "@/app/api";
import { useFlowStore } from "@/app/store/flowStore";

jest.mock("react-hot-toast", () => ({ error: jest.fn() }));

jest.mock("@/app/api", () => ({
  ...jest.requireActual("@/app/api"),
  api: {
    getExecutionPlan: jest.fn(),
  },
}));

let spacesInStore: { id: string; name: string; selector: object }[] = [];

jest.mock("@/app/store/flowStore", () => {
  const { create } = jest.requireActual("zustand");
  const useFlowStore = create((set: (state: object) => void) => ({
    selectedSpaceId: null,
    setSelectedSpaceId: (spaceId: string | null) =>
      set({ selectedSpaceId: spaceId }),
  }));
  return {
    useFlowStore,
    useSpaces: () => spacesInStore,
    useSelectedSpaceId: () =>
      useFlowStore(
        (s: { selectedSpaceId: string | null }) => s.selectedSpaceId
      ),
    useSetSelectedSpaceId: () =>
      useFlowStore(
        (s: { setSelectedSpaceId: (id: string | null) => void }) =>
          s.setSelectedSpaceId
      ),
  };
});

const mockApi = api as jest.Mocked<typeof api>;

describe("UIContext", () => {
  beforeEach(() => {
    jest.clearAllMocks();
    useFlowStore.setState({ selectedSpaceId: null });
    spacesInStore = [
      {
        id: "risk",
        name: "Risk",
        selector: { language: "argyll", source: "true" },
      },
    ];
  });

  const wrapper = ({ children }: { children: React.ReactNode }) => (
    <UIProvider>{children}</UIProvider>
  );

  test("throws error when used outside provider", () => {
    const consoleSpy = jest.spyOn(console, "error");

    expect(() => {
      renderHook(() => useUI());
    }).toThrow("useUI must be used within a UIProvider");

    consoleSpy.mockRestore();
  });

  test("provides initial state", () => {
    const { result } = renderHook(() => useUI(), { wrapper });

    expect(result.current.previewPlan).toBeNull();
    expect(result.current.goalSteps).toEqual([]);
    expect(result.current.focusedPreviewAttribute).toBeNull();
  });

  test("setGoalSteps updates state", () => {
    const { result } = renderHook(() => useUI(), { wrapper });

    act(() => {
      result.current.setGoalSteps([["step-1", "step-2"]]);
    });

    expect(result.current.goalSteps).toEqual([["step-1", "step-2"]]);
  });

  test("setFocusedPreviewAttribute updates state", () => {
    const { result } = renderHook(() => useUI(), { wrapper });

    act(() => {
      result.current.setFocusedPreviewAttribute("quantity");
    });
    expect(result.current.focusedPreviewAttribute).toBe("quantity");

    act(() => {
      result.current.setFocusedPreviewAttribute(null);
    });
    expect(result.current.focusedPreviewAttribute).toBeNull();
  });

  test("group focus preserves Goals and preview", () => {
    const { result } = renderHook(() => useUI(), { wrapper });
    const goals = [["primary"], ["fallback"]];
    act(() => result.current.setGoalSteps(goals));
    act(() => result.current.setHoveredGoalSet(0));
    expect(result.current.hoveredGoalSet).toBe(0);
    expect(result.current.goalSteps).toBe(goals);
    act(() => result.current.setHoveredGoalSet(null));
    expect(result.current.hoveredGoalSet).toBeNull();
    expect(mockApi.getExecutionPlan).not.toHaveBeenCalled();
  });

  test("hover preview resets after Goals or Space change", () => {
    const { result } = renderHook(() => useUI(), { wrapper });
    act(() => result.current.setGoalSteps([["primary"], ["fallback"]]));
    act(() => result.current.setHoveredGoalSet(0));
    act(() => result.current.setGoalSteps([["primary"]]));
    expect(result.current.hoveredGoalSet).toBeNull();
    act(() => result.current.setHoveredGoalSet(0));
    act(() => result.current.setSpaceId("risk"));
    expect(result.current.hoveredGoalSet).toBeNull();
  });

  test("a Space change clears highlighted Steps", () => {
    const { result } = renderHook(() => useUI(), { wrapper });
    act(() => result.current.setHighlightedStepIds(["a"]));
    expect(result.current.highlightedStepIds).toEqual(["a"]);
    act(() => result.current.setSpaceId("risk"));
    expect(result.current.highlightedStepIds).toEqual([]);
  });

  test("a Goal change clears highlighted Steps", () => {
    const { result } = renderHook(() => useUI(), { wrapper });
    act(() => result.current.setHighlightedStepIds(["a"]));
    act(() => result.current.setGoalSteps([["b"]]));
    expect(result.current.highlightedStepIds).toEqual([]);
  });

  test.each<[string, (el: HTMLElement) => void, string[]]>([
    ["a click clears", (el) => fireEvent.click(el), []],
    ["Enter clears", (el) => fireEvent.keyDown(el, { key: "Enter" }), []],
    ["Escape clears", (el) => fireEvent.keyDown(el, { key: "Escape" }), []],
    ["typing keeps", (el) => fireEvent.keyDown(el, { key: "a" }), ["a"]],
    [
      "a view control keeps",
      (el) => {
        el.className = "react-flow__panel";
        fireEvent.click(el);
        fireEvent.keyDown(el, { key: "Enter" });
      },
      ["a"],
    ],
    [
      "Escape on a view control clears",
      (el) => {
        el.className = "react-flow__panel";
        fireEvent.keyDown(el, { key: "Escape" });
      },
      [],
    ],
  ])("%s highlighted Steps", (_name, interact, expected) => {
    const { result } = renderHook(() => useUI(), { wrapper });
    const target = document.body.appendChild(document.createElement("button"));
    target.addEventListener("click", (e) => e.stopPropagation());

    act(() => result.current.setHighlightedStepIds(["a"]));
    act(() => interact(target));
    target.remove();

    expect(result.current.highlightedStepIds).toEqual(expected);
  });

  test("updatePreviewPlan calls API and updates state", async () => {
    const mockPlan = {
      steps: {},
      attributes: {},
      goals: { steps: ["step-1"] },
      required: [],
    };

    mockApi.getExecutionPlan.mockResolvedValue(mockPlan);

    const { result } = renderHook(() => useUI(), { wrapper });

    await act(async () => {
      await result.current.updatePreviewPlan([["step-1"], []], {
        foo: ["bar"],
      });
    });

    expect(mockApi.getExecutionPlan).toHaveBeenCalledWith({
      goalSteps: [["step-1"]],
      initialState: { foo: ["bar"] },
      spaceId: undefined,
      signal: expect.any(AbortSignal),
    });
    expect(result.current.previewPlan).toEqual(mockPlan);
  });

  test("updatePreviewPlan clears plan when goalSteps is empty", async () => {
    const { result } = renderHook(() => useUI(), { wrapper });

    await act(async () => {
      await result.current.updatePreviewPlan([], {});
    });

    expect(mockApi.getExecutionPlan).not.toHaveBeenCalled();
    expect(result.current.previewPlan).toBeNull();
  });

  test("shows the server detail when a plan preview returns 500", async () => {
    const detail = "feed seed required";
    mockApi.getExecutionPlan.mockRejectedValue(
      new ProblemError(detail, { detail, status: 500 })
    );

    const { result } = renderHook(() => useUI(), { wrapper });

    await act(async () => {
      await result.current.updatePreviewPlan([["step-1"]], {});
    });

    expect(toast.error).toHaveBeenCalledWith(
      t("overview.previewFailed", { error: detail }),
      { id: "plan-preview-error" }
    );
    expect(result.current.previewPlan).toBeNull();
  });

  test("explains malformed previews", async () => {
    const { result } = renderHook(() => useUI(), { wrapper });
    mockApi.getExecutionPlan.mockRejectedValueOnce(new SyntaxError("<html>"));
    await act(() => result.current.updatePreviewPlan([["step-1"]], {}));
    expect(toast.error).toHaveBeenCalledWith(
      t("overview.previewFailed", { error: t("overview.invalidPlan") }),
      expect.anything()
    );
  });

  test("updatePreviewPlan ignores abort errors", async () => {
    const abortError = new Error("Aborted");
    abortError.name = "AbortError";
    mockApi.getExecutionPlan.mockRejectedValue(abortError);

    const { result } = renderHook(() => useUI(), { wrapper });

    await act(async () => {
      await result.current.updatePreviewPlan([["step-1"]], {});
    });

    expect(toast.error).not.toHaveBeenCalled();
  });

  test("updatePreviewPlan ignores canceled errors", async () => {
    const cancelError = Object.assign(new Error("Canceled"), {
      code: "ERR_CANCELED",
    });
    mockApi.getExecutionPlan.mockRejectedValue(cancelError);

    const { result } = renderHook(() => useUI(), { wrapper });

    await act(async () => {
      await result.current.updatePreviewPlan([["step-1"]], {});
    });

    expect(toast.error).not.toHaveBeenCalled();
  });

  test("ignores a late server error after clearing the preview", async () => {
    const { result } = renderHook(() => useUI(), { wrapper });
    mockApi.getExecutionPlan.mockRejectedValueOnce(new Error("Old request"));
    await act(async () => {
      const request = result.current.updatePreviewPlan([["step-1"]], {});
      result.current.clearPreviewPlan();
      await request;
    });
    expect(toast.error).not.toHaveBeenCalled();
  });

  test("updatePreviewPlan aborts previous request", async () => {
    let resolveFirst: (value: ExecutionPlan) => void = () => {};
    const firstPromise = new Promise<ExecutionPlan>((resolve) => {
      resolveFirst = resolve;
    });

    mockApi.getExecutionPlan.mockImplementation(() => firstPromise);

    const { result } = renderHook(() => useUI(), { wrapper });

    act(() => {
      result.current.updatePreviewPlan([["step-1"]], {});
    });

    const mockPlan2 = {
      steps: {},
      attributes: {},
      goals: { steps: ["step-2"] },
      required: [],
    } as ExecutionPlan;

    mockApi.getExecutionPlan.mockResolvedValue(mockPlan2);
    await act(async () => {
      await result.current.updatePreviewPlan([["step-2"]], {});
    });

    resolveFirst({
      steps: {},
      attributes: {},
      goals: { steps: ["step-1"] },
      required: [],
    });

    await waitFor(() => {
      expect(result.current.previewPlan).toEqual(mockPlan2);
    });
  });

  test("clearPreviewPlan clears the plan but keeps hover focus", async () => {
    const mockPlan = {
      steps: {},
      attributes: {},
      goals: { steps: ["step-1"] },
      required: [],
    };

    mockApi.getExecutionPlan.mockResolvedValue(mockPlan);

    const { result } = renderHook(() => useUI(), { wrapper });

    await act(async () => {
      await result.current.updatePreviewPlan([["step-1"]], {});
    });

    expect(result.current.previewPlan).toEqual(mockPlan);

    act(() => {
      result.current.setFocusedPreviewAttribute("quantity");
    });

    expect(result.current.focusedPreviewAttribute).toBe("quantity");

    act(() => {
      result.current.clearPreviewPlan();
    });

    expect(result.current.previewPlan).toBeNull();
    expect(result.current.focusedPreviewAttribute).toBe("quantity");
  });

  test("hovered attribute wins over focused attribute", () => {
    const { result } = renderHook(() => useUI(), { wrapper });

    act(() => result.current.setFocusedPreviewAttribute("quantity"));
    expect(result.current.activePreviewAttribute).toBe("quantity");

    act(() => result.current.setHoveredPreviewAttribute("price"));
    expect(result.current.activePreviewAttribute).toBe("price");

    act(() => result.current.setHoveredPreviewAttribute(null));
    expect(result.current.activePreviewAttribute).toBe("quantity");
  });

  test("aborts pending request on unmount", async () => {
    let abortSignal: AbortSignal | undefined;
    mockApi.getExecutionPlan.mockImplementation(
      (request: { signal?: AbortSignal }) => {
        abortSignal = request.signal;
        return new Promise(() => {}); // Never resolves
      }
    );

    const { result, unmount } = renderHook(() => useUI(), { wrapper });

    act(() => {
      result.current.updatePreviewPlan([["step-1"]], {});
    });

    unmount();

    expect(abortSignal?.aborted).toBe(true);
  });

  test("keeps a selected Space that still exists", () => {
    const { result } = renderHook(() => useUI(), { wrapper });

    act(() => result.current.setSpaceId("risk"));

    expect(result.current.spaceId).toBe("risk");
  });

  test("remembers the selected Space when the page remounts", () => {
    const first = renderHook(() => useUI(), { wrapper });
    act(() => first.result.current.setSpaceId("risk"));
    first.unmount();

    const { result } = renderHook(() => useUI(), { wrapper });

    expect(result.current.spaceId).toBe("risk");
  });

  test("clears the selected Space once it is deleted", async () => {
    const { result, rerender } = renderHook(() => useUI(), { wrapper });

    act(() => result.current.setSpaceId("risk"));
    expect(result.current.spaceId).toBe("risk");

    spacesInStore = [];
    rerender();

    await waitFor(() => expect(result.current.spaceId).toBeNull());
  });

  test("keeps a new selection until its Space arrives", () => {
    const { result, rerender } = renderHook(() => useUI(), { wrapper });

    act(() => result.current.setSpaceId("trading"));
    expect(result.current.spaceId).toBe("trading");

    spacesInStore = [
      ...spacesInStore,
      {
        id: "trading",
        name: "Trading",
        selector: { language: "argyll", source: "true" },
      },
    ];
    rerender();

    expect(result.current.spaceId).toBe("trading");
  });

  test("diagramContainerRef is provided", () => {
    const { result } = renderHook(() => useUI(), { wrapper });

    expect(result.current.diagramContainerRef).toBeDefined();
    expect(result.current.diagramContainerRef.current).toBeNull();
  });
});
