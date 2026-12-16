import React, {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
} from "react";
import { api, ExecutionPlan, GoalSets } from "@/app/api";
import {
  useSelectedSpaceId,
  useSetSelectedSpaceId,
  useSpaces,
} from "@/app/store/flowStore";
import { nonEmptyGoalSets } from "@/utils/goalSets";

interface UIContextType {
  diagramContainerRef: React.RefObject<HTMLDivElement | null>;
  panelRef: React.RefObject<HTMLDivElement | null>;
  focusedPreviewAttribute: string | null;
  setFocusedPreviewAttribute: (attribute: string | null) => void;
  setHoveredPreviewAttribute: (attribute: string | null) => void;
  activePreviewAttribute: string | null;
  previewPlan: ExecutionPlan | null;
  setPreviewPlan: (plan: ExecutionPlan | null) => void;
  goalSteps: GoalSets;
  hoveredGoalSet: number | null;
  setHoveredGoalSet: (index: number | null) => void;
  setGoalSteps: (goals: GoalSets) => void;
  spaceId: string | null;
  setSpaceId: (spaceId: string | null) => void;
  flowInit: Record<string, any>;
  setFlowInit: (init: Record<string, any>) => void;
  updatePreviewPlan: (
    goalSteps: GoalSets,
    initialState: Record<string, any>
  ) => Promise<void>;
  clearPreviewPlan: () => void;
}

const UIContext = createContext<UIContextType | undefined>(undefined);

export const UIProvider: React.FC<{ children: React.ReactNode }> = ({
  children,
}) => {
  const [previewPlan, setPreviewPlanState] = useState<ExecutionPlan | null>(
    null
  );
  const [focusedPreviewAttribute, setFocusedPreviewAttribute] = useState<
    string | null
  >(null);
  const [hoveredPreviewAttribute, setHoveredPreviewAttribute] = useState<
    string | null
  >(null);
  const [goalSteps, setGoalStepsState] = useState<GoalSets>([]);
  const [hoveredGoalSet, setHoveredGoalSet] = useState<number | null>(null);
  const [flowInit, setFlowInit] = useState<Record<string, any>>({});
  const spaceId = useSelectedSpaceId();
  const selectSpace = useSetSelectedSpaceId();
  const spaces = useSpaces();
  const diagramContainerRef = useRef<HTMLDivElement>(null);
  const panelRef = useRef<HTMLDivElement>(null);
  const abortControllerRef = useRef<AbortController | null>(null);
  const previousSpaceIdsRef = useRef(new Set(spaces.map((space) => space.id)));
  // Read by updatePreviewPlan so its identity stays stable across space changes
  const spaceIdRef = useRef<string | null>(spaceId);

  useEffect(() => {
    spaceIdRef.current = spaceId;
  }, [spaceId]);

  const setPreviewPlan = useCallback((plan: ExecutionPlan | null) => {
    setPreviewPlanState(plan);
  }, []);

  const setGoalSteps = useCallback((goals: GoalSets) => {
    setGoalStepsState(goals);
    setHoveredGoalSet(null);
  }, []);

  const updatePreviewPlan = useCallback(
    async (goals: GoalSets, initialState: Record<string, any>) => {
      if (abortControllerRef.current) {
        abortControllerRef.current.abort();
      }

      const goalSteps = nonEmptyGoalSets(goals);
      if (goalSteps.length === 0) {
        setPreviewPlanState(null);
        return;
      }

      const abortController = new AbortController();
      abortControllerRef.current = abortController;

      try {
        const plan = await api.getExecutionPlan({
          goalSteps,
          initialState,
          spaceId: spaceIdRef.current ?? undefined,
          signal: abortController.signal,
        });

        if (!abortController.signal.aborted) {
          setPreviewPlanState(plan);
        }
      } catch (error: any) {
        if (error?.name !== "AbortError" && error?.code !== "ERR_CANCELED") {
          console.error("Failed to update preview plan:", error);
          setPreviewPlanState(null);
        }
      }
    },
    []
  );

  const setSpaceId = useCallback(
    (nextSpaceId: string | null) => {
      if (abortControllerRef.current) {
        abortControllerRef.current.abort();
        abortControllerRef.current = null;
      }
      spaceIdRef.current = nextSpaceId;
      selectSpace(nextSpaceId);
      setGoalStepsState([]);
      setHoveredGoalSet(null);
      setPreviewPlanState(null);
      setFocusedPreviewAttribute(null);
      setHoveredPreviewAttribute(null);
    },
    [selectSpace]
  );

  // Clear a selected Space when it disappears, but allow a new selection to
  // arrive before its catalog event.
  useEffect(() => {
    const previous = previousSpaceIdsRef.current;
    const current = new Set(spaces.map((space) => space.id));
    previousSpaceIdsRef.current = current;
    if (spaceId && previous.has(spaceId) && !current.has(spaceId)) {
      setSpaceId(null);
    }
  }, [spaces, spaceId, setSpaceId]);

  const clearPreviewPlan = useCallback(() => {
    if (abortControllerRef.current) {
      abortControllerRef.current.abort();
      abortControllerRef.current = null;
    }
    setPreviewPlanState(null);
  }, []);

  React.useEffect(() => {
    return () => {
      if (abortControllerRef.current) {
        abortControllerRef.current.abort();
      }
    };
  }, []);

  const value = useMemo(
    () => ({
      diagramContainerRef,
      panelRef,
      focusedPreviewAttribute,
      setFocusedPreviewAttribute,
      setHoveredPreviewAttribute,
      activePreviewAttribute:
        hoveredPreviewAttribute ?? focusedPreviewAttribute,
      previewPlan,
      setPreviewPlan,
      goalSteps,
      hoveredGoalSet,
      setHoveredGoalSet,
      updatePreviewPlan,
      clearPreviewPlan,
      setGoalSteps,
      spaceId,
      setSpaceId,
      flowInit,
      setFlowInit,
    }),
    [
      focusedPreviewAttribute,
      setFocusedPreviewAttribute,
      hoveredPreviewAttribute,
      previewPlan,
      setPreviewPlan,
      goalSteps,
      hoveredGoalSet,
      updatePreviewPlan,
      clearPreviewPlan,
      setGoalSteps,
      spaceId,
      setSpaceId,
      flowInit,
    ]
  );

  return <UIContext.Provider value={value}>{children}</UIContext.Provider>;
};

export const useUI = () => {
  const context = useContext(UIContext);
  if (context === undefined) {
    throw new Error("useUI must be used within a UIProvider");
  }
  return context;
};
