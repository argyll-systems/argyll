import { useState } from "react";
import { ChatView, fromGoalSets } from "@/app/api";
import { useUI } from "@/app/contexts/UIContext";
import { useAgentCapabilities } from "@/app/hooks/useAgentCapabilities";
import { useLocale, useT } from "@/app/i18n";
import { useChatStore } from "@/app/store/chatStore";
import { useSelectedFlow } from "@/app/store/flowStore";
import { nonEmptyGoalSets } from "@/utils/goalSets";

export const useChatBox = () => {
  const t = useT();
  const { providers, problems = [] } = useAgentCapabilities();
  const discoveryErrors = problems.map((problem) =>
    [
      problem.instance,
      problem.status && `(${problem.status})`,
      problem.detail || problem.title || t("stepEditor.agentDiscoveryFailed"),
    ]
      .filter(Boolean)
      .join(" ")
  );
  const chat = useChatStore();
  const { spaceId, goalSteps, flowInit, chatRef } = useUI();
  const flowId = useSelectedFlow();
  const locale = useLocale();
  const [draft, setDraft] = useState("");

  const chatProviders = providers
    .map(({ provider, models }) => ({
      provider,
      models: (models ?? [])
        .filter(({ orchestrator }) => orchestrator)
        .map(({ id }) => id),
    }))
    .filter(({ models }) => models.length > 0);
  const models =
    chatProviders.find((item) => item.provider === chat.provider)?.models ?? [];
  const isReady = models.includes(chat.model);

  const handleSubmit = () => {
    const content = draft.trim();
    const goals = nonEmptyGoalSets(goalSteps);
    const view: ChatView = {
      space_id: spaceId ?? undefined,
      flow_id: flowId ?? undefined,
      goals: goals.length > 0 ? fromGoalSets(goals) : undefined,
      init: Object.keys(flowInit).length > 0 ? flowInit : undefined,
      locale,
    };
    setDraft("");
    void chat.send(content, view);
  };

  return {
    chatRef,
    providers: chatProviders.map((item) => item.provider),
    models,
    provider: chat.provider,
    model: chat.model,
    messages: chat.messages,
    isPending: chat.isPending,
    error: [chat.error, ...discoveryErrors].filter(Boolean).join("\n") || null,
    isComposerDisabled: !isReady,
    draft,
    setDraft,
    setProvider: chat.setProvider,
    setModel: chat.setModel,
    close: chat.toggleOpen,
    handleSubmit,
  };
};
