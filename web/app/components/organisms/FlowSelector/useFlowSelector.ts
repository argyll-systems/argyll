import React, { useState } from "react";
import { useNavigate } from "react-router-dom";
import { useT } from "@/app/i18n";
import { useKeyboardShortcuts } from "@/app/hooks/useKeyboardShortcuts";
import {
  useFlows,
  useFlowsHasMore,
  useFlowsLoading,
  useLoadFlows,
  useLoadMoreFlows,
  useSelectedFlow,
  useSetVisibleFlowIDs,
} from "@/app/store/flowStore";
import { useFlowDropdownManagement } from "./useFlowDropdownManagement";
import { useFlowFromUrl } from "./useFlowFromUrl";

const VISIBLE_FLOW_IDS_DELAY_MS = 150;
const VISIBLE_FLOW_ID_SELECTOR = "[data-flow-id]";
const SEARCH_FOCUS_DELAY_MS = 100;

const visibleFlowIDs = (menu: HTMLDivElement): string[] => {
  const top = menu.getBoundingClientRect().top + menu.clientTop;
  const bottom = top + menu.clientHeight;
  const items = Array.from(
    menu.querySelectorAll<HTMLElement>(VISIBLE_FLOW_ID_SELECTOR)
  );

  return items
    .filter((item) => {
      const rect = item.getBoundingClientRect();
      if (rect.height === 0) {
        return true;
      }

      return rect.bottom > top && rect.top < bottom;
    })
    .map((item) => item.dataset.flowId)
    .filter((flowID): flowID is string => !!flowID);
};

export const useFlowSelector = () => {
  const t = useT();
  const navigate = useNavigate();
  useFlowFromUrl();
  const flows = useFlows();
  const selectedFlow = useSelectedFlow();
  const hasMoreFlows = useFlowsHasMore();
  const isLoadingFlows = useFlowsLoading();
  const loadFlows = useLoadFlows();
  const loadMoreFlows = useLoadMoreFlows();
  const setVisibleFlowIDs = useSetVisibleFlowIDs();

  const dropdown = useFlowDropdownManagement(flows, selectedFlow);
  const {
    isDropdownOpen,
    setIsDropdownOpen,
    scrollTop,
    searchInputRef,
    dropdownRef,
    filteredFlows,
  } = dropdown;

  const [isShortcutsModalOpen, setIsShortcutsModalOpen] = useState(false);

  React.useEffect(() => {
    if (!isDropdownOpen) {
      setVisibleFlowIDs([]);
      return () => {
        setVisibleFlowIDs([]);
      };
    }

    const timeout = setTimeout(() => {
      const menu = dropdownRef.current;
      if (!menu) {
        setVisibleFlowIDs([]);
        return;
      }

      setVisibleFlowIDs(visibleFlowIDs(menu));
    }, VISIBLE_FLOW_IDS_DELAY_MS);

    return () => {
      clearTimeout(timeout);
    };
  }, [
    dropdownRef,
    filteredFlows,
    scrollTop,
    setVisibleFlowIDs,
    isDropdownOpen,
  ]);

  React.useEffect(() => {
    if (!isDropdownOpen) {
      return;
    }
    void loadFlows();
  }, [loadFlows, isDropdownOpen]);

  useKeyboardShortcuts(
    [
      {
        key: "/",
        description: t("flowSelector.focusSearch"),
        handler: () => {
          if (!isDropdownOpen) {
            setIsDropdownOpen(true);
            setTimeout(
              () => searchInputRef.current?.focus(),
              SEARCH_FOCUS_DELAY_MS
            );
          }
        },
      },
      {
        key: "?",
        description: t("flowSelector.showShortcuts"),
        handler: () => {
          setIsShortcutsModalOpen(true);
        },
      },
    ],
    !isShortcutsModalOpen
  );

  return {
    dropdown,
    selectedFlow,
    hasMoreFlows,
    isLoadingFlows,
    loadMoreFlows,
    isShortcutsModalOpen,
    closeShortcutsModal: () => setIsShortcutsModalOpen(false),
    navigateToOverview: () => navigate("/"),
  };
};
