import React from "react";
import { createPortal } from "react-dom";
import { IconSearch } from "@/utils/iconRegistry";
import TextField from "@/app/components/molecules/TextField";
import { useT } from "@/app/i18n";
import dropdownStyles from "@/app/styles/components/dropdown.module.css";
import { useFlowDropdownManagement } from "./useFlowDropdownManagement";
import { useFlowSelectorDropdown } from "./useFlowSelectorDropdown";
import styles from "./FlowSelectorDropdown.module.css";

const BLUR_CLOSE_DELAY_MS = 100;

type FlowSelectorDropdownProps = ReturnType<
  typeof useFlowDropdownManagement
> & {
  menuHost: HTMLElement | null;
  hasMoreFlows: boolean;
  isLoadingFlows: boolean;
  loadMoreFlows: () => Promise<void>;
};

const FlowSelectorDropdown: React.FC<FlowSelectorDropdownProps> = ({
  isDropdownOpen,
  setIsDropdownOpen,
  searchTerm,
  selectedIndex,
  setSelectedIndex,
  searchInputRef,
  dropdownRef,
  filteredFlows,
  handleSearchChange,
  handleKeyDown,
  setScrollTop,
  selectedFlow,
  selectFlow,
  flows,
  closeDropdown,
  menuHost,
  hasMoreFlows,
  isLoadingFlows,
  loadMoreFlows,
}) => {
  const t = useT();
  const {
    handleDropdownScroll,
    setListRef,
    listClassName,
    flowRows,
    selectedProgressStatus,
    SelectedStatusIcon,
  } = useFlowSelectorDropdown({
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
  });

  const dropdownMenu = isDropdownOpen ? (
    <div className={styles.dropdownPanel} data-ui-overlay="dropdown">
      <div className={styles.dropdownSearch}>
        <TextField
          ref={searchInputRef}
          icon={<IconSearch />}
          placeholder={t("flowSelector.searchPlaceholder")}
          value={searchTerm}
          onChange={handleSearchChange}
          onKeyDown={handleKeyDown}
          onBlur={() => setTimeout(() => closeDropdown(), BLUR_CLOSE_DELAY_MS)}
          className={styles.dropdownSearchField}
          autoFocus
        />
      </div>
      <div
        className={listClassName}
        ref={setListRef}
        onScroll={handleDropdownScroll}
      >
        {flowRows.map(
          ({ flow, index, className, progressStatus, StatusIcon }) => (
            <button
              type="button"
              key={flow.id}
              data-flow-id={flow.id}
              className={className}
              onMouseEnter={() => setSelectedIndex(index)}
              onMouseDown={(e) => {
                e.preventDefault();
                selectFlow(flow.id);
                closeDropdown();
              }}
            >
              <StatusIcon
                className={`progress-icon ${progressStatus || "pending"}`}
              />
              <span className={dropdownStyles.itemLabel}>{flow.id}</span>
            </button>
          )
        )}
        {filteredFlows.length === 0 && searchTerm && (
          <div
            className={`${dropdownStyles.item} ${styles.dropdownItem} ${styles.noResults}`}
          >
            {t("flowSelector.noFlowsFound")}
          </div>
        )}
        {isLoadingFlows && (
          <div
            className={`${dropdownStyles.item} ${styles.dropdownItem} ${styles.noResults}`}
          >
            {t("flowSelector.loadingMore")}
          </div>
        )}
        {!isLoadingFlows && hasMoreFlows && (
          <button
            type="button"
            className={`${dropdownStyles.item} ${styles.dropdownItem} ${styles.loadMore}`}
            onMouseDown={(e) => {
              e.preventDefault();
              void loadMoreFlows();
            }}
          >
            {t("flowSelector.loadMore")}
          </button>
        )}
      </div>
    </div>
  ) : null;

  return (
    <div className={styles.dropdown}>
      <button
        onClick={() => setIsDropdownOpen(!isDropdownOpen)}
        className={styles.select}
      >
        {selectedFlow ? (
          <>
            <SelectedStatusIcon
              className={`progress-icon ${selectedProgressStatus || "pending"}`}
            />
            <span className={dropdownStyles.itemLabel}>{selectedFlow}</span>
          </>
        ) : (
          t("flowSelector.selectFlow")
        )}
      </button>
      {menuHost && dropdownMenu && createPortal(dropdownMenu, menuHost)}
    </div>
  );
};

export default FlowSelectorDropdown;
