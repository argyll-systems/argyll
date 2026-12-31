import React from "react";
import { render, screen } from "@testing-library/react";
import OverviewDiagramView from "./OverviewDiagramView";
import { t } from "@/app/testUtils/i18n";
import { DiagramSelectionProvider } from "@/app/contexts/DiagramSelectionContext";
import { useEdgeCalculation } from "@/app/hooks/useEdgeCalculation";
import { AttributeRole, Step } from "@/app/api";

const reactFlowMock = jest.fn(({ children }: any) => (
  <div data-testid="react-flow">{children}</div>
));
const previewHookState = {
  previewPlan: null as any,
  hoveredGoalSet: null as number | null,
  clearActiveSet: jest.fn(),
  highlightedStepIds: [] as string[],
  setHighlightedStepIds: jest.fn(),
  cancelHighlight: jest.fn(),
  spaceId: null as string | null,
  setSpaceId: jest.fn(),
};
let viewportZoom = 1;

jest.mock("@xyflow/react", () => ({
  ReactFlow: (props: any) => reactFlowMock(props),
  ControlButton: ({
    children,
    ...props
  }: React.ButtonHTMLAttributes<HTMLButtonElement>) => (
    <button type="button" {...props}>
      {children}
    </button>
  ),
  Panel: ({ children }: { children?: React.ReactNode }) => (
    <div data-testid="panel">{children}</div>
  ),
  PanelPosition: {
    BottomRight: "bottom-right",
  },
  MiniMap: () => <div data-testid="mini-map" />,
  Background: () => <div data-testid="background" />,
  BackgroundVariant: { Dots: "dots" },
  ReactFlowProvider: ({ children }: { children: React.ReactNode }) => (
    <>{children}</>
  ),
  useNodesState: (nodes: any[]) => [nodes, jest.fn(), jest.fn()],
  useViewport: () => ({ zoom: viewportZoom }),
  useReactFlow: () => ({
    fitView: jest.fn(),
    setViewport: jest.fn(),
    zoomIn: jest.fn(),
    zoomOut: jest.fn(),
  }),
}));

jest.mock("@/utils/nodePositioning", () => ({
  loadNodePositions: jest.fn(() => ({})),
  saveNodePositions: jest.fn(),
}));

jest.mock("@/utils/stepUtils", () => ({
  sortStepsByType: jest.fn((steps) => steps),
}));

jest.mock("@/app/contexts/UIContext", () => ({
  UIProvider: ({ children }: { children: React.ReactNode }) => <>{children}</>,
  useUI: () => ({
    hoveredGoalSet: previewHookState.hoveredGoalSet,
    goalSteps: [],
    setGoalSteps: jest.fn(),
    activePreviewAttribute: null,
    setHoveredPreviewAttribute: jest.fn(),
    setPreviewPlan: jest.fn(),
    updatePreviewPlan: jest.fn(),
    clearPreviewPlan: jest.fn(),
    previewPlan: null,
    diagramContainerRef: { current: null },
    panelRef: { current: null },
    highlightedStepIds: previewHookState.highlightedStepIds,
    setHighlightedStepIds: previewHookState.setHighlightedStepIds,
    cancelHighlight: previewHookState.cancelHighlight,
    spaceId: previewHookState.spaceId,
    setSpaceId: previewHookState.setSpaceId,
  }),
}));

const mockSpaceSelection = { risk: new Set(["a"]) };
jest.mock("@/app/store/flowStore", () => ({
  ...jest.requireActual("@/app/store/flowStore"),
  useSpaceSelection: () => mockSpaceSelection,
}));

jest.mock("@/app/hooks/useFitView", () => ({
  useFitView: () => jest.fn(),
}));

jest.mock("@/app/hooks/useKeyboardShortcuts", () => ({
  useKeyboardShortcuts: jest.fn(),
}));

jest.mock("./useKeyboardNavigation", () => ({
  useKeyboardNavigation: () => ({
    handleArrowUp: jest.fn(),
    handleArrowDown: jest.fn(),
    handleArrowLeft: jest.fn(),
    handleArrowRight: jest.fn(),
    handleEnter: jest.fn(),
    handleEscape: jest.fn(),
  }),
}));

jest.mock("@/app/hooks/useDiagramViewport", () => ({
  useDiagramViewport: () => ({
    handleViewportChange: jest.fn(),
    shouldFitView: true,
    savedViewport: null,
    markRestored: jest.fn(),
    requestFit: jest.fn(),
    markFitApplied: jest.fn(),
  }),
}));

jest.mock("./useExecutionPlanPreview", () => ({
  useExecutionPlanPreview: () => ({
    previewPlan: previewHookState.previewPlan,
    handleStepClick: jest.fn(),
    clearActiveSet: previewHookState.clearActiveSet,
  }),
}));

const mockVisibility = { hideAll: false };

jest.mock("./useStepVisibility", () => ({
  useStepVisibility: (steps: Step[]) => ({
    visibleSteps: mockVisibility.hideAll ? [] : steps,
    previewStepIds: new Set(steps.map((step) => step.id)),
  }),
}));

jest.mock("./useNodeCalculation", () => ({
  useNodeCalculation: () => [],
}));

jest.mock("@/app/hooks/useEdgeCalculation", () => ({
  useEdgeCalculation: jest.fn(),
}));

jest.mock("./useAutoLayout", () => ({
  useAutoLayout: (nodes: any) => nodes,
}));

jest.mock("./useLayoutPlan", () => ({
  useLayoutPlan: () => ({ plan: [] }),
}));

describe("OverviewDiagramView", () => {
  const useEdgeCalculationMock = useEdgeCalculation as jest.Mock;

  beforeEach(() => {
    jest.clearAllMocks();
    useEdgeCalculationMock.mockReturnValue([]);
    previewHookState.previewPlan = null;
    previewHookState.hoveredGoalSet = null;
    previewHookState.highlightedStepIds = [];
    previewHookState.spaceId = null;
    viewportZoom = 1;
  });

  it("renders diagram scaffolding", () => {
    const { getByTestId } = render(
      <DiagramSelectionProvider
        value={{
          goalSteps: [],
          setGoalSteps: jest.fn(),
        }}
      >
        <OverviewDiagramView
          steps={[
            { id: "s1", name: "Step 1", type: "service", attributes: {} },
          ]}
        />
      </DiagramSelectionProvider>
    );

    expect(getByTestId("react-flow")).toBeInTheDocument();
  });

  it("renders an empty canvas when no steps", () => {
    const { getByTestId } = render(
      <DiagramSelectionProvider
        value={{
          goalSteps: [],
          setGoalSteps: jest.fn(),
        }}
      >
        <OverviewDiagramView steps={[]} />
      </DiagramSelectionProvider>
    );

    expect(getByTestId("react-flow")).toBeInTheDocument();
    expect(
      getByTestId("react-flow").textContent?.includes(
        t("overview.noStepsWatermark")
      )
    ).toBe(true);
  });

  it("renders the hidden state when no steps are visible", () => {
    mockVisibility.hideAll = true;
    const { getByText } = render(
      <DiagramSelectionProvider
        value={{
          goalSteps: [],
          setGoalSteps: jest.fn(),
        }}
      >
        <OverviewDiagramView
          steps={[
            { id: "s", name: "S", type: "service", attributes: {} } as Step,
          ]}
        />
      </DiagramSelectionProvider>
    );
    mockVisibility.hideAll = false;

    expect(getByText(t("overview.noVisibleTitle"))).toBeInTheDocument();
  });

  it("renders with goal steps selected", () => {
    const { getByTestId } = render(
      <DiagramSelectionProvider
        value={{
          goalSteps: [["s1"]],
          setGoalSteps: jest.fn(),
        }}
      >
        <OverviewDiagramView
          steps={[
            { id: "s1", name: "Step 1", type: "service", attributes: {} },
          ]}
        />
      </DiagramSelectionProvider>
    );

    expect(getByTestId("react-flow")).toBeInTheDocument();
  });

  it("renders floating preview hud when preview is active", () => {
    previewHookState.previewPlan = {
      goals: { steps: ["s1"] },
      steps: {
        s1: {
          step: { id: "s1", name: "Step 1", type: "service", attributes: {} },
          inputs: {},
        },
        s2: {
          step: { id: "s2", name: "Step 2", type: "service", attributes: {} },
          inputs: {},
        },
      },
      excluded: [],
    };

    render(
      <DiagramSelectionProvider
        value={{
          goalSteps: [["s1"]],
          setGoalSteps: jest.fn(),
        }}
      >
        <OverviewDiagramView
          steps={[
            { id: "s1", name: "Step 1", type: "service", attributes: {} },
          ]}
        />
      </DiagramSelectionProvider>
    );

    expect(
      screen.getByText(`${t("overview.previewLabel")} · ${t("goals.primary")}`)
    ).toBeInTheDocument();
    expect(
      screen.getByText(t("overview.previewGoals", { count: 1 }))
    ).toBeInTheDocument();
    expect(
      screen.getByText(t("overview.previewSteps", { count: 1 }))
    ).toBeInTheDocument();
  });

  it("hides the preview hud while the plan is for another goal", () => {
    previewHookState.previewPlan = {
      goals: { steps: ["other"] },
      steps: {},
      excluded: [],
    };

    render(
      <DiagramSelectionProvider
        value={{ goalSteps: [["s1"]], setGoalSteps: jest.fn() }}
      >
        <OverviewDiagramView
          steps={[
            { id: "s1", name: "Step 1", type: "service", attributes: {} },
          ]}
        />
      </DiagramSelectionProvider>
    );

    expect(
      screen.queryByText(t("overview.previewGoals", { count: 1 }))
    ).not.toBeInTheDocument();
  });

  it("clears highlighted Steps when a drag starts", () => {
    render(
      <DiagramSelectionProvider
        value={{ goalSteps: [], setGoalSteps: jest.fn() }}
      >
        <OverviewDiagramView steps={[]} />
      </DiagramSelectionProvider>
    );
    reactFlowMock.mock.calls[0][0].onNodeDragStart();
    expect(previewHookState.cancelHighlight).toHaveBeenCalled();
  });

  it("re-enters the element under the pointer after a drag", () => {
    const target = document.createElement("div");
    const onMouseOver = jest.fn();
    target.addEventListener("mouseover", onMouseOver);
    document.elementFromPoint = jest.fn(() => target);

    render(
      <DiagramSelectionProvider
        value={{ goalSteps: [], setGoalSteps: jest.fn() }}
      >
        <OverviewDiagramView steps={[]} />
      </DiagramSelectionProvider>
    );
    const props = reactFlowMock.mock.calls[0][0];
    props.onNodeDragStop(new MouseEvent("mouseup", { clientX: 5, clientY: 6 }));

    expect(document.elementFromPoint).toHaveBeenCalledWith(5, 6);
    expect(onMouseOver).toHaveBeenCalledTimes(1);
  });

  it("passes calculated edges directly to ReactFlow", () => {
    const initialEdges = [{ id: "e1-2", style: { stroke: "#111111" } }];
    useEdgeCalculationMock.mockReturnValue(initialEdges);

    render(
      <DiagramSelectionProvider
        value={{
          goalSteps: [],
          setGoalSteps: jest.fn(),
        }}
      >
        <OverviewDiagramView
          steps={[
            { id: "s1", name: "Step 1", type: "service", attributes: {} },
          ]}
        />
      </DiagramSelectionProvider>
    );

    expect(reactFlowMock).toHaveBeenCalled();
    const props = reactFlowMock.mock.calls[0][0];
    expect(props.edges).toBe(initialEdges);
  });

  it("previews hovered branches and returns to the last group on leave", () => {
    const steps: Step[] = [
      {
        id: "source",
        name: "Source",
        type: "service",
        attributes: {
          value: { role: AttributeRole.Output },
        },
      },
      {
        id: "primary",
        name: "Primary",
        type: "service",
        attributes: {
          value: { role: AttributeRole.Required },
        },
      },
      { id: "fallback", name: "Fallback", type: "service", attributes: {} },
    ];
    previewHookState.previewPlan = {
      goals: { steps: ["primary"], else: { steps: ["fallback"] } },
      steps: Object.fromEntries(steps.map((step) => [step.id, step])),
    };
    const selection = {
      goalSteps: [["primary"], ["fallback"]],
      setGoalSteps: jest.fn(),
    };
    const view = () => (
      <DiagramSelectionProvider value={selection}>
        <OverviewDiagramView steps={steps} />
      </DiagramSelectionProvider>
    );
    const { rerender } = render(view());
    expect(useEdgeCalculationMock).toHaveBeenLastCalledWith(
      steps,
      new Set(["fallback"]),
      null
    );
    previewHookState.hoveredGoalSet = 0;
    rerender(view());
    expect(useEdgeCalculationMock).toHaveBeenLastCalledWith(
      steps,
      new Set(["primary", "source"]),
      null
    );
    previewHookState.hoveredGoalSet = null;
    rerender(view());
    expect(useEdgeCalculationMock).toHaveBeenLastCalledWith(
      steps,
      new Set(["fallback"]),
      null
    );
    expect(selection.setGoalSteps).not.toHaveBeenCalled();
  });

  it("clears the current else branch on a pane click", () => {
    render(
      <DiagramSelectionProvider
        value={{ goalSteps: [["primary"]], setGoalSteps: jest.fn() }}
      >
        <OverviewDiagramView
          steps={[
            { id: "primary", name: "Primary", type: "service", attributes: {} },
          ]}
        />
      </DiagramSelectionProvider>
    );

    reactFlowMock.mock.calls.at(-1)![0].onPaneClick();
    expect(previewHookState.clearActiveSet).toHaveBeenCalled();
  });

  it.each([
    ["leaves the Space for a highlighted Step outside it", ["b"], [[null]]],
    ["stays in the Space that holds the highlighted Step", ["a"], []],
  ])("%s", (_, highlighted, spaceCalls) => {
    previewHookState.highlightedStepIds = highlighted;
    previewHookState.spaceId = "risk";
    render(
      <DiagramSelectionProvider
        value={{ goalSteps: [], setGoalSteps: jest.fn() }}
      >
        <OverviewDiagramView
          steps={[
            { id: "a", name: "A", type: "service", attributes: {} },
            { id: "b", name: "B", type: "service", attributes: {} },
          ]}
        />
      </DiagramSelectionProvider>
    );

    expect(previewHookState.setSpaceId.mock.calls).toEqual(spaceCalls);
  });

  it("uses macOS-style trackpad gestures", () => {
    render(
      <DiagramSelectionProvider
        value={{
          goalSteps: [],
          setGoalSteps: jest.fn(),
        }}
      >
        <OverviewDiagramView
          steps={[
            { id: "s1", name: "Step 1", type: "service", attributes: {} },
          ]}
        />
      </DiagramSelectionProvider>
    );

    expect(reactFlowMock).toHaveBeenCalled();
    const props = reactFlowMock.mock.calls[0][0];
    expect(props.panOnScroll).toBe(true);
    expect(props.zoomOnScroll).toBe(false);
    expect(props.zoomOnPinch).toBe(true);
  });
});
