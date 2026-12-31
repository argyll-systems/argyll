import { renderHook, act } from "@testing-library/react";
import { useFitView } from "./useFitView";

const mockGetNodes = jest.fn();
const mockGetNodesBounds = jest.fn();
const mockGetZoom = jest.fn();
const mockSetViewport = jest.fn();

jest.mock("@xyflow/react", () => ({
  useReactFlow: () => ({
    getNodes: mockGetNodes,
    getNodesBounds: mockGetNodesBounds,
    getZoom: mockGetZoom,
    setViewport: mockSetViewport,
  }),
  getViewportForBounds: (
    bounds: { width: number; height: number },
    width: number,
    height: number,
    minZoom: number,
    maxZoom: number
  ) => ({
    x: width / 2 - 100,
    y: height / 2 - 50,
    zoom: Math.min(
      Math.max(
        Math.min((width * 0.8) / bounds.width, (height * 0.8) / bounds.height),
        minZoom
      ),
      maxZoom
    ),
  }),
}));

const containerRef = { current: null as HTMLDivElement | null };
const panelRef = { current: null as HTMLDivElement | null };
const chatRef = { current: null as HTMLElement | null };

jest.mock("@/app/contexts/UIContext", () => ({
  useUI: () => ({
    diagramContainerRef: containerRef,
    panelRef,
    chatRef,
    focusedPreviewAttribute: null,
    setFocusedPreviewAttribute: jest.fn(),
    previewPlan: null,
    setPreviewPlan: jest.fn(),
    goalSteps: [],
    setGoalSteps: jest.fn(),
    updatePreviewPlan: jest.fn(),
    clearPreviewPlan: jest.fn(),
  }),
}));

const makeContainer = (w: number, h: number): HTMLDivElement =>
  ({ clientWidth: w, clientHeight: h }) as unknown as HTMLDivElement;

const makePanel = (width: number): HTMLDivElement =>
  ({ offsetWidth: width }) as unknown as HTMLDivElement;

describe("useFitView", () => {
  beforeEach(() => {
    jest.clearAllMocks();
    mockGetNodes.mockReturnValue([{ id: "n1" }]);
    mockGetNodesBounds.mockReturnValue({ x: 0, y: 0, width: 200, height: 100 });
    mockGetZoom.mockReturnValue(1);
    containerRef.current = null;
    panelRef.current = null;
    chatRef.current = null;
  });

  test("fits only the named Steps", () => {
    mockGetNodes.mockReturnValue([{ id: "n1" }, { id: "n2" }, { id: "n3" }]);
    containerRef.current = makeContainer(1000, 800);

    const { result } = renderHook(() => useFitView());
    act(() => result.current(["n1", "n3"]));

    expect(mockGetNodesBounds).toHaveBeenCalledWith([
      { id: "n1" },
      { id: "n3" },
    ]);
  });

  test.each([
    ["keeps the zoom when the named Steps fit", 200, 1.5, 1.5],
    ["keeps the zoom when they fit without padding", 950, 1, 1],
    ["zooms in when the named Steps are small", 200, 0.4, 1],
    ["zooms out when the named Steps do not fit", 1600, 1, 0.5],
  ])("%s", (_name, width, zoom, expected) => {
    mockGetNodesBounds.mockReturnValue({ x: 0, y: 0, width, height: 100 });
    mockGetZoom.mockReturnValue(zoom);
    containerRef.current = makeContainer(1000, 800);

    const { result } = renderHook(() => useFitView());
    act(() => result.current(["n1"]));

    expect(mockSetViewport.mock.calls[0][0].zoom).toBe(expected);
  });

  test("fits between the panel and an open chat", () => {
    containerRef.current = makeContainer(1000, 800);
    panelRef.current = makePanel(260);
    chatRef.current = { offsetLeft: 600 } as HTMLElement;

    const { result } = renderHook(() => useFitView());
    act(() => result.current());

    expect(mockSetViewport.mock.calls[0][0].x).toBe(70 + 260);
  });

  test("uses the full width when the panel is stacked", () => {
    containerRef.current = makeContainer(1000, 800);
    panelRef.current = makePanel(1000);

    const { result } = renderHook(() => useFitView());
    act(() => result.current());

    expect(mockSetViewport.mock.calls[0][0].x).toBe(400);
  });

  test("does nothing when nodes are empty", () => {
    mockGetNodes.mockReturnValue([]);
    containerRef.current = makeContainer(1000, 800);

    const { result } = renderHook(() => useFitView());
    act(() => result.current());

    expect(mockSetViewport).not.toHaveBeenCalled();
  });

  test("does nothing when container ref is null", () => {
    containerRef.current = null;

    const { result } = renderHook(() => useFitView());
    act(() => result.current());

    expect(mockSetViewport).not.toHaveBeenCalled();
  });

  test("uses the full container height", () => {
    containerRef.current = makeContainer(1000, 800);
    panelRef.current = null;

    const { result } = renderHook(() => useFitView());
    act(() => result.current());

    expect(mockSetViewport).toHaveBeenCalled();
    const call = mockSetViewport.mock.calls[0][0];
    expect(call.y).toBe(350);
    expect(call.zoom).toBe(2);
  });

  test("offsets x by panel width when panel ref is set", () => {
    containerRef.current = makeContainer(1000, 800);
    panelRef.current = makePanel(260);

    const { result } = renderHook(() => useFitView());
    act(() => result.current());

    expect(mockSetViewport).toHaveBeenCalled();
    const call = mockSetViewport.mock.calls[0][0];
    // The visible width is 740, so x is 740/2-100=270 before the panel offset
    expect(call.x).toBe(270 + 260);
  });

  test("does not offset x when panel ref is null", () => {
    containerRef.current = makeContainer(1000, 800);
    panelRef.current = null;

    const { result } = renderHook(() => useFitView());
    act(() => result.current());

    expect(mockSetViewport).toHaveBeenCalled();
    const call = mockSetViewport.mock.calls[0][0];
    // The full width of 1000 is visible, so x is 1000/2-100=400
    expect(call.x).toBe(400);
  });
});
