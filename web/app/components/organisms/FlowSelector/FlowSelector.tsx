import React, { lazy, Suspense, useState } from "react";
import { createPortal } from "react-dom";
import { IconNavigateOverview } from "@/utils/iconRegistry";
import { useT } from "@/app/i18n";
import SegmentedGroup from "@/app/components/molecules/SegmentedGroup";
import FlowSelectorDropdown from "./FlowSelectorDropdown";
import { useFlowSelector } from "./useFlowSelector";
import styles from "./FlowSelector.module.css";

const KeyboardShortcutsModal = lazy(
  () => import("@/app/components/molecules/KeyboardShortcutsModal")
);

const FlowSelectorContent: React.FC = () => {
  const t = useT();
  const {
    dropdown,
    selectedFlow,
    hasMoreFlows,
    isLoadingFlows,
    loadMoreFlows,
    isShortcutsModalOpen,
    closeShortcutsModal,
    navigateToOverview,
  } = useFlowSelector();
  const [panel, setPanel] = useState<HTMLDivElement | null>(null);

  return (
    <div className={styles.header}>
      {selectedFlow && (
        <button
          onClick={navigateToOverview}
          className={styles.overviewButton}
          title={t("flowSelector.backToOverview")}
          aria-label={t("flowSelector.backToOverview")}
        >
          <IconNavigateOverview
            className={styles.buttonIcon}
            aria-hidden="true"
          />
        </button>
      )}
      <div className={styles.selector} ref={setPanel}>
        <div className={styles.selectorRow}>
          <h1 className={styles.titleText}>{t("flowSelector.title")}</h1>
          <a
            href="https://www.argyll.app/"
            target="_blank"
            rel="noreferrer"
            className={styles.titleLink}
            aria-label={t("flowSelector.siteLabel")}
          >
            <img
              src="/argyll-logo.png"
              alt={t("flowSelector.logoAlt")}
              className={styles.icon}
              width={123}
              height={77}
            />
          </a>
          <SegmentedGroup className={styles.selectorGroup}>
            <FlowSelectorDropdown
              {...dropdown}
              menuHost={panel}
              hasMoreFlows={hasMoreFlows}
              isLoadingFlows={isLoadingFlows}
              loadMoreFlows={loadMoreFlows}
            />
          </SegmentedGroup>
        </div>
        <Suspense fallback={null}>
          {isShortcutsModalOpen &&
            createPortal(
              <KeyboardShortcutsModal
                isOpen={isShortcutsModalOpen}
                onClose={closeShortcutsModal}
              />,
              document.body
            )}
        </Suspense>
      </div>
    </div>
  );
};

const FlowSelector: React.FC = () => <FlowSelectorContent />;

export default FlowSelector;
