import React from "react";
import { FlowSummary } from "@/app/api";
import { useFlowCompensating } from "@/app/store/flowStore";
import { useScrollFade } from "@/app/hooks/useScrollFade";
import dropdownStyles from "@/app/styles/components/dropdown.module.css";
import fadeStyles from "@/app/styles/components/scrollFade.module.css";
import { getProgressIcon } from "@/utils/progressUtils";
import { mapFlowStatusToProgressStatus } from "./flowSelectorUtils";
import styles from "./FlowSelectorDropdown.module.css";

const LOAD_MORE_THRESHOLD_PX = 40;

export interface FlowSelectorDropdownOptions {
  selectedIndex: number;
  selectedFlow: string | null;
  filteredFlows: FlowSummary[];
  flows: FlowSummary[];
  setScrollTop: (scrollTop: number) => void;
  hasMoreFlows: boolean;
  isLoadingFlows: boolean;
  loadMoreFlows: () => Promise<void>;
  isDropdownOpen: boolean;
  dropdownRef: React.RefObject<HTMLDivElement | null>;
}

export const useFlowSelectorDropdown = ({
  selectedIndex,
  selectedFlow,
  filteredFlows,
  flows,
  setScrollTop,
  hasMoreFlows,
  isLoadingFlows,
  loadMoreFlows,
  isDropdownOpen,
  dropdownRef,
}: FlowSelectorDropdownOptions) => {
  const isCompensating = useFlowCompensating();
  const { scrollRef, showTopFade, showBottomFade } =
    useScrollFade(isDropdownOpen);

  const setListRef = (node: HTMLDivElement | null) => {
    dropdownRef.current = node;
    scrollRef.current = node;
  };

  const listClassName = [
    styles.dropdownMenu,
    showTopFade && fadeStyles.fadeTop,
    showBottomFade && fadeStyles.fadeBottom,
  ]
    .filter(Boolean)
    .join(" ");

  const handleDropdownScroll = (e: React.UIEvent<HTMLDivElement>) => {
    setScrollTop(e.currentTarget.scrollTop);

    if (!hasMoreFlows || isLoadingFlows) {
      return;
    }
    const target = e.currentTarget;
    const isNearBottom =
      target.scrollTop + target.clientHeight >=
      target.scrollHeight - LOAD_MORE_THRESHOLD_PX;
    if (isNearBottom) {
      void loadMoreFlows();
    }
  };

  const flowRows = filteredFlows.map((flow, index) => {
    const isHighlighted = selectedIndex === index;
    const isSelected = selectedFlow === flow.id;
    const progressStatus =
      isSelected && isCompensating
        ? "compensating"
        : mapFlowStatusToProgressStatus(flow.status);
    const className = [
      dropdownStyles.item,
      styles.dropdownItem,
      isHighlighted && styles.dropdownItemHighlighted,
      isSelected && dropdownStyles.itemActive,
      isSelected && styles.dropdownItemSelected,
    ]
      .filter(Boolean)
      .join(" ");
    return {
      flow,
      index,
      className,
      progressStatus,
      StatusIcon: getProgressIcon(progressStatus),
    };
  });

  const selectedSummary = flows.find((w) => w.id === selectedFlow);
  const selectedProgressStatus = isCompensating
    ? "compensating"
    : mapFlowStatusToProgressStatus(selectedSummary?.status ?? "pending");
  const SelectedStatusIcon = getProgressIcon(selectedProgressStatus);

  return {
    handleDropdownScroll,
    setListRef,
    listClassName,
    flowRows,
    selectedProgressStatus,
    SelectedStatusIcon,
  };
};
