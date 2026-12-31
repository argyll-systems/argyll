import { useEffect } from "react";
import { useNavigate } from "react-router-dom";
import { useUI } from "@/app/contexts/UIContext";
import { shownType, useChatAction } from "@/app/hooks/useChatAction";
import { useChatStore } from "@/app/store/chatStore";
import {
  useExecutions,
  useFlowData,
  useFlowLoading,
  useFlowNotFound,
  useResolvedAttributes,
  useSelectedFlow,
  useSteps,
} from "@/app/store/flowStore";
import { isValidTimestamp } from "@/utils/dates";

export const useLiveDiagram = () => {
  const selectedFlow = useSelectedFlow();
  const flowData = useFlowData();
  const executions = useExecutions();
  const resolved = useResolvedAttributes();
  const loading = useFlowLoading();
  const flowNotFound = useFlowNotFound();
  const steps = useSteps();
  const { clearPreviewPlan, setGoalSteps } = useUI();
  const navigate = useNavigate();
  const chatAction = useChatStore((state) => state.action);

  useEffect(() => {
    clearPreviewPlan();
    setGoalSteps([]);
  }, [clearPreviewPlan, setGoalSteps]);

  useChatAction({
    flow: ([id]) => {
      if (id !== selectedFlow) navigate(`/flow/${id}`);
    },
  });

  useEffect(() => {
    if (chatAction && shownType(chatAction) !== "flow") navigate("/");
  }, [chatAction, navigate]);

  const notFoundId = flowNotFound && !loading ? selectedFlow : null;
  const startedAt =
    flowData && isValidTimestamp(flowData.started_at)
      ? new Date(flowData.started_at).toLocaleString()
      : null;
  const endedAt =
    flowData?.completed_at && isValidTimestamp(flowData.completed_at)
      ? new Date(flowData.completed_at).toLocaleString()
      : null;

  return {
    flowData,
    executions,
    resolved,
    steps,
    notFoundId,
    startedAt,
    endedAt,
  };
};
