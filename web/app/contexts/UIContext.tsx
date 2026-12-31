import React, {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
} from "react";
import { GoalSets } from "@/app/api";
import { useCancelHighlight } from "@/app/hooks/useCancelHighlight";
import { usePlanPreview } from "@/app/hooks/usePlanPreview";
import {
  useSelectedSpaceId,
  useSetSelectedSpaceId,
  useSpaces,
} from "@/app/store/flowStore";

interface UIContextType extends ReturnType<typeof usePlanPreview> {
  diagramContainerRef: React.RefObject<HTMLDivElement | null>;
  panelRef: React.RefObject<HTMLDivElement | null>;
  chatRef: React.RefObject<HTMLElement | null>;
  focusedPreviewAttribute: string | null;
  setFocusedPreviewAttribute: (attribute: string | null) => void;
  setHoveredPreviewAttribute: (attribute: string | null) => void;
  activePreviewAttribute: string | null;
  goalSteps: GoalSets;
  hoveredGoalSet: number | null;
  setHoveredGoalSet: (idx: number | null) => void;
  setGoalSteps: (goals: GoalSets) => void;
  highlightedStepIds: string[];
  setHighlightedStepIds: (stepIds: string[]) => void;
  spaceId: string | null;
  setSpaceId: (spaceId: string | null) => void;
  flowInit: Record<string, any>;
  setFlowInit: (init: Record<string, any>) => void;
}

const UIContext = createContext<UIContextType | undefined>(undefined);

export const UIProvider: React.FC<{ children: React.ReactNode }> = ({
  children,
}) => {
  const [focusedPreviewAttribute, setFocusedPreviewAttribute] = useState<
    string | null
  >(null);
  const [hoveredPreviewAttribute, setHoveredPreviewAttribute] = useState<
    string | null
  >(null);
  const [goalSteps, setGoalStepsState] = useState<GoalSets>([]);
  const [hoveredGoalSet, setHoveredGoalSet] = useState<number | null>(null);
  const [highlightedStepIds, setHighlightedStepIds] = useState<string[]>([]);
  const [flowInit, setFlowInit] = useState<Record<string, any>>({});
  const spaceId = useSelectedSpaceId();
  const selectSpace = useSetSelectedSpaceId();
  const spaces = useSpaces();
  const diagramContainerRef = useRef<HTMLDivElement>(null);
  const panelRef = useRef<HTMLDivElement>(null);
  const chatRef = useRef<HTMLElement>(null);
  const { previewPlan, updatePreviewPlan, clearPreviewPlan } =
    usePlanPreview(spaceId);
  const previousSpaceIdsRef = useRef(new Set(spaces.map((space) => space.id)));
  const setGoalSteps = useCallback((goals: GoalSets) => {
    setGoalStepsState(goals);
    setHoveredGoalSet(null);
    setHighlightedStepIds([]);
  }, []);

  const cancelHighlight = useCallback(() => setHighlightedStepIds([]), []);
  useCancelHighlight(highlightedStepIds.length > 0, cancelHighlight);

  const setSpaceId = useCallback(
    (nextSpaceId: string | null) => {
      clearPreviewPlan();
      selectSpace(nextSpaceId);
      setGoalStepsState([]);
      setHoveredGoalSet(null);
      setHighlightedStepIds([]);
      setFocusedPreviewAttribute(null);
      setHoveredPreviewAttribute(null);
    },
    [clearPreviewPlan, selectSpace]
  );

  // Clear a selected Space when it disappears, but allow a new selection to
  // arrive before its catalog event.
  useEffect(() => {
    const prev = previousSpaceIdsRef.current;
    const curr = new Set(spaces.map((space) => space.id));
    previousSpaceIdsRef.current = curr;
    const hasDisappeared = !!spaceId && prev.has(spaceId) && !curr.has(spaceId);
    if (hasDisappeared) setSpaceId(null);
  }, [spaces, spaceId, setSpaceId]);

  const value = useMemo(
    () => ({
      diagramContainerRef,
      panelRef,
      chatRef,
      focusedPreviewAttribute,
      setFocusedPreviewAttribute,
      setHoveredPreviewAttribute,
      activePreviewAttribute:
        hoveredPreviewAttribute ?? focusedPreviewAttribute,
      previewPlan,
      goalSteps,
      hoveredGoalSet,
      setHoveredGoalSet,
      updatePreviewPlan,
      clearPreviewPlan,
      setGoalSteps,
      highlightedStepIds,
      setHighlightedStepIds,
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
      goalSteps,
      hoveredGoalSet,
      updatePreviewPlan,
      clearPreviewPlan,
      setGoalSteps,
      highlightedStepIds,
      spaceId,
      setSpaceId,
      flowInit,
    ]
  );

  return <UIContext.Provider value={value}>{children}</UIContext.Provider>;
};

export const useUI = () => {
  const ctx = useContext(UIContext);
  if (ctx === undefined) {
    throw new Error("useUI must be used within a UIProvider");
  }
  return ctx;
};
