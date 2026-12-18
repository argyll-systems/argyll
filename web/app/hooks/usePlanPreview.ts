import { useCallback, useEffect, useRef, useState } from "react";
import toast from "react-hot-toast";
import { api, ExecutionPlan, GoalSets } from "@/app/api";
import { useT } from "@/app/i18n";
import { nonEmptyGoalSets } from "@/utils/goalSets";

const isCancelled = (error: unknown): boolean => {
  if (!error || typeof error !== "object") return false;
  return (
    ("name" in error && error.name === "AbortError") ||
    ("code" in error && error.code === "ERR_CANCELED")
  );
};

export const usePlanPreview = (spaceId?: string | null) => {
  const t = useT();
  const [previewPlan, setPreviewPlan] = useState<ExecutionPlan | null>(null);
  const request = useRef<AbortController | null>(null);
  const clearPreviewPlan = useCallback(() => {
    request.current?.abort();
    setPreviewPlan(null);
  }, []);

  useEffect(() => () => request.current?.abort(), []);

  const updatePreviewPlan = useCallback(
    async (goals: GoalSets, initialState: ExecutionPlan["init"]) => {
      const goalSteps = nonEmptyGoalSets(goals);
      if (!goalSteps.length) {
        clearPreviewPlan();
        return;
      }
      request.current?.abort();
      const controller = new AbortController();
      request.current = controller;
      const { signal } = controller;
      try {
        const plan = await api.getExecutionPlan({
          goalSteps,
          initialState,
          spaceId: spaceId || undefined,
          signal,
        });
        if (!signal.aborted) setPreviewPlan(plan);
      } catch (error) {
        if (signal.aborted || isCancelled(error)) return;
        setPreviewPlan(null);
        const message =
          error instanceof SyntaxError
            ? t("overview.invalidPlan")
            : error instanceof Error
              ? error.message
              : "";
        toast.error(
          t("overview.previewFailed", {
            error: message || t("flowCreate.unknownError"),
          }),
          { id: "plan-preview-error" }
        );
      }
    },
    [clearPreviewPlan, spaceId, t]
  );

  return { previewPlan, updatePreviewPlan, clearPreviewPlan };
};
