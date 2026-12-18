import { useState, useRef, useCallback, useEffect, useMemo } from "react";
import { useNavigate } from "react-router-dom";
import {
  useSteps,
  useLoadFlows,
  useAddFlow,
  useRemoveFlow,
} from "@/app/store/flowStore";
import { useUI } from "@/app/contexts/UIContext";
import { useThrottledValue } from "@/app/contexts/useThrottledValue";
import { api, GoalSets } from "@/app/api";
import { nonEmptyGoalSets } from "@/utils/goalSets";
import {
  addRequiredDefaults,
  parseState,
  parseStateDraft,
  filterDefaultValues,
} from "@/utils/stateUtils";
import { formatJSON } from "@/utils/jsonUtils";
import { snapshotFlowPositions } from "@/utils/nodePositioning";
import toast from "react-hot-toast";
import { useT } from "@/app/i18n";
import { generatePadded } from "@/utils/flowUtils";

const PREVIEW_DELAY_MS = 500;

export const useFlowCreation = () => {
  const t = useT();
  const navigate = useNavigate();
  const steps = useSteps();
  const loadFlows = useLoadFlows();
  const addFlow = useAddFlow();
  const removeFlow = useRemoveFlow();
  const {
    previewPlan,
    updatePreviewPlan,
    clearPreviewPlan,
    flowInit,
    goalSteps,
    setGoalSteps,
    spaceId,
    setFlowInit,
  } = useUI();

  const [newID, setNewID] = useState("");
  const [initialState, setInitialState] = useState("{}");
  const [creating, setCreating] = useState(false);
  const isIDManuallyEdited = useRef(false);
  const setIDManuallyEdited = useCallback((edited: boolean) => {
    isIDManuallyEdited.current = edited;
  }, []);

  const resetForm = useCallback(() => {
    setNewID("");
    setGoalSteps([]);
    setInitialState("{}");
    isIDManuallyEdited.current = false;
    clearPreviewPlan();
  }, [clearPreviewPlan, setGoalSteps]);

  const planGoals = useMemo(() => nonEmptyGoalSets(goalSteps), [goalSteps]);
  const handleStepChange = useCallback(
    (goals: GoalSets) => {
      setGoalSteps(goals);
      const state = parseStateDraft(initialState);
      if (!nonEmptyGoalSets(goals).length) {
        clearPreviewPlan();
        if (state) setInitialState(formatJSON(filterDefaultValues(state)));
        return;
      }
      const init = state ? filterDefaultValues(state) : flowInit;
      setFlowInit(init);
      void updatePreviewPlan(goals, init);
    },
    [
      setGoalSteps,
      setFlowInit,
      initialState,
      flowInit,
      clearPreviewPlan,
      updatePreviewPlan,
    ]
  );

  const lastGoal = planGoals.at(-1)?.at(-1);
  const goalName = steps.find((step) => step.id === lastGoal)?.name || lastGoal;
  useEffect(() => {
    if (!goalName || isIDManuallyEdited.current) return;
    const prefix = goalName
      .toLowerCase()
      .replace(/[^a-z0-9]+/g, "-")
      .replace(/^-+|-+$/g, "");
    setNewID(`${prefix}-${generatePadded()}`);
  }, [goalName]);

  // A late preview must not overwrite edits made while the request was pending.
  useEffect(() => {
    if (!previewPlan) return;
    setInitialState((current) => {
      const state = parseStateDraft(current);
      if (!state) return current;
      const withDefaults = addRequiredDefaults(state, previewPlan);
      return Object.keys(withDefaults).length === Object.keys(state).length
        ? current
        : formatJSON(withDefaults);
    });
  }, [previewPlan]);

  const throttledInitialState = useThrottledValue(
    initialState,
    PREVIEW_DELAY_MS
  );
  useEffect(() => {
    if (initialState !== throttledInitialState) return;
    const state = parseStateDraft(throttledInitialState);
    if (!state) return;
    const init = filterDefaultValues(state);
    if (JSON.stringify(init) === JSON.stringify(flowInit)) return;
    setFlowInit(init);
    if (planGoals.length) void updatePreviewPlan(planGoals, init);
  }, [
    initialState,
    throttledInitialState,
    planGoals,
    flowInit,
    setFlowInit,
    updatePreviewPlan,
  ]);

  const handleCreateFlow = useCallback(async () => {
    if (!newID.trim() || planGoals.length === 0) return;

    const flowId = newID.trim();
    // Blank fields are absent; explicit lists declare resolved values
    const parsedState = filterDefaultValues(parseState(initialState));

    snapshotFlowPositions(
      flowId,
      spaceId ? { type: "space", spaceId } : { type: "overview" }
    );
    addFlow({
      id: flowId,
      status: "pending",
      timestamp: new Date().toISOString(),
    });

    setCreating(true);

    try {
      await api.startFlow({
        id: flowId,
        goalSteps: planGoals,
        initialState: parsedState,
        spaceId: spaceId ?? undefined,
      });
      await loadFlows();
      resetForm();
      navigate(`/flow/${flowId}`);
    } catch (error: any) {
      const errorMessage = error?.message || t("flowCreate.unknownError");

      removeFlow(flowId);
      toast.error(t("flowCreate.createFailed", { error: errorMessage }));
      navigate("/");
    } finally {
      setCreating(false);
    }
  }, [
    newID,
    planGoals,
    addFlow,
    navigate,
    loadFlows,
    removeFlow,
    initialState,
    spaceId,
    resetForm,
    t,
  ]);

  return {
    newID,
    setNewID,
    setIDManuallyEdited,
    handleStepChange,
    initialState,
    setInitialState,
    creating,
    handleCreateFlow,
    steps,
  };
};
