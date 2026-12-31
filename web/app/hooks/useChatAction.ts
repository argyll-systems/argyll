import { useEffect } from "react";
import type { ChatAction, ChatItemType, Goals } from "@/app/api";
import { useChatStore } from "@/app/store/chatStore";

type ItemHandlers = { [K in ChatItemType]?: (ids: string[]) => void };

interface ChatActionHandlers extends ItemHandlers {
  goals?: (goals: Goals) => void;
}

const isModalOpen = () =>
  document.querySelector('[data-ui-overlay="modal"]') !== null;

export const shownType = (action: ChatAction): ChatItemType | undefined => {
  if (action.type !== "show") return undefined;
  const { items = [] } = action;
  const step = items.find(({ type }) => type === "step");
  return (step ?? items[0])?.type;
};

const findHandler = (action: ChatAction, handlers: ChatActionHandlers) => {
  if (action.type === "select_goals") {
    const selectGoals = handlers.goals;
    return selectGoals && (() => selectGoals(action.goals));
  }
  const type = shownType(action);
  if (!type) return () => {};
  const show = handlers[type];
  const { items = [] } = action;
  const ids = items.filter((item) => item.type === type).map(({ id }) => id);
  return show && (() => show(ids));
};

export const useChatAction = (handlers: ChatActionHandlers) => {
  const action = useChatStore((state) => state.action);
  const clearAction = useChatStore((state) => state.clearAction);

  useEffect(() => {
    if (!action) return;
    const handle = findHandler(action, handlers);
    if (!handle) return;
    clearAction();
    if (!isModalOpen()) handle();
  }, [action, clearAction, handlers]);
};
