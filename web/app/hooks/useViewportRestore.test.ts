import { act, renderHook } from "@testing-library/react";
import {
  getViewportForKey,
  saveViewportState,
} from "@/utils/viewportPersistence";
import { useViewportRestore } from "./useViewportRestore";

const mockSetViewport = jest.fn();
const mockReactFlow = { setViewport: mockSetViewport };
jest.mock("@xyflow/react", () => ({
  useReactFlow: () => mockReactFlow,
}));

const mockFitView = jest.fn();
jest.mock("@/app/hooks/useFitView", () => ({
  useFitView: () => mockFitView,
}));

const SAVED = { x: 1, y: 2, zoom: 1 };
const MOVED = { x: 3, y: 4, zoom: 1 };
const NODES = [{ id: "a" }, { id: "b" }];

const settle = () => act(() => void jest.runAllTimers());

const renderRestore = (focusStepIds?: string[]) => {
  const hook = renderHook(
    (stepIds?: string[]) => useViewportRestore("overview", NODES, stepIds),
    { initialProps: focusStepIds }
  );
  settle();
  return hook;
};

describe("useViewportRestore", () => {
  beforeEach(() => {
    jest.useFakeTimers();
    jest.clearAllMocks();
    localStorage.clear();
  });

  afterEach(() => {
    jest.useRealTimers();
  });

  test("fits every Step without a saved viewport", () => {
    renderRestore();
    expect(mockFitView.mock.calls).toEqual([[undefined]]);
  });

  test("restores a saved viewport", () => {
    saveViewportState("overview", SAVED);
    renderRestore();
    expect(mockSetViewport).toHaveBeenCalledWith(SAVED);
    expect(mockFitView).not.toHaveBeenCalled();
  });

  test("fits focused Steps over a saved viewport", () => {
    saveViewportState("overview", SAVED);
    const { rerender } = renderRestore();
    rerender(["b"]);
    settle();
    expect(mockFitView.mock.calls).toEqual([[["b"]]]);
  });

  test("keeps the viewport when the focus clears", () => {
    const { rerender } = renderRestore(["b"]);
    mockFitView.mockClear();
    rerender([]);
    settle();
    expect(mockFitView).not.toHaveBeenCalled();
  });

  test("ignores focused Steps outside the diagram", () => {
    saveViewportState("overview", SAVED);
    renderRestore(["gone"]);
    expect(mockFitView).not.toHaveBeenCalled();
  });

  test("saves viewport changes once the first fit is applied", () => {
    const { result } = renderHook(() => useViewportRestore("overview", NODES));
    act(() => result.current(MOVED));
    expect(getViewportForKey("overview")).toBeNull();
    settle();
    act(() => result.current(MOVED));
    expect(getViewportForKey("overview")).toEqual(MOVED);
  });
});
