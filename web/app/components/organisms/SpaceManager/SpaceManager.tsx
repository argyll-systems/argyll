import React from "react";
import ManagerList from "@/app/components/molecules/ManagerList";
import ManagerListItem from "@/app/components/molecules/ManagerListItem";
import Modal from "@/app/components/molecules/Modal";
import { useT } from "@/app/i18n";
import { useTagVocabulary } from "@/app/hooks/useTagVocabulary";
import SpaceManagerDetailsStep from "./SpaceManagerDetailsStep";
import SpaceManagerFooter from "./SpaceManagerFooter";
import SpaceManagerReviewStep from "./SpaceManagerReviewStep";
import SpaceManagerSelectorStep from "./SpaceManagerSelectorStep";
import { EDITOR_STEPS, REVIEW_STEP } from "./spaceManagerUtils";
import { useSpaceEditor } from "./useSpaceEditor";
import styles from "./SpaceManager.module.css";

interface SpaceManagerProps {
  isOpen: boolean;
  onClose: () => void;
  highlightedIds?: string[];
}

const titleKey = (isEditing: boolean, editingId: string | null): string => {
  if (!isEditing) return "spaceManager.title";
  return editingId ? "spaceManager.updateTitle" : "spaceManager.createTitle";
};

const SpaceManager: React.FC<SpaceManagerProps> = ({
  isOpen,
  onClose,
  highlightedIds,
}) => {
  const t = useT();
  const tagVocabulary = useTagVocabulary();
  const editor = useSpaceEditor(onClose);
  const { currentPreview, draft, editingId, editorStep, error, isEditing } =
    editor;
  const isEditScriptDisabled =
    editor.hasQBE && (!editor.hasValidQBE || !currentPreview);

  return (
    <Modal
      isOpen={isOpen}
      onClose={editor.handleClose}
      title={t(titleKey(isEditing, editingId))}
      width={760}
      footer={<SpaceManagerFooter editor={editor} />}
    >
      {isEditing && (
        <div className={styles.editor}>
          <ol className={styles.stepper}>
            {EDITOR_STEPS.map((label, idx) => (
              <li
                key={label}
                className={[
                  styles.step,
                  idx === editorStep && styles.stepActive,
                  idx < editorStep && styles.stepComplete,
                ]
                  .filter(Boolean)
                  .join(" ")}
                aria-current={idx === editorStep ? "step" : undefined}
              >
                {t(label)}
              </li>
            ))}
          </ol>

          {editorStep === 0 && (
            <SpaceManagerSelectorStep
              terms={draft.qbe}
              suggestions={tagVocabulary}
              onTermsChange={(qbe) => editor.patchDraft({ qbe })}
              onEditScript={editor.handleEditScript}
              isAddDisabled={!editor.hasValidQBE}
              isEditScriptDisabled={isEditScriptDisabled}
            />
          )}

          {editorStep === REVIEW_STEP && (
            <SpaceManagerReviewStep
              selector={editor.reviewSelector}
              isScriptMode={draft.scriptMode}
              onScriptChange={(selector) => editor.patchDraft({ selector })}
              onEditScript={editor.handleEditScript}
            />
          )}

          {editorStep === 1 && (
            <SpaceManagerDetailsStep
              draft={draft}
              isIdLocked={editingId !== null}
              onPatch={editor.patchDraft}
              selectorDescription={editor.selectorDescription}
            />
          )}

          <div className={styles.matches}>
            {currentPreview &&
              t("spaceManager.matchingSteps", {
                count: currentPreview.step_ids.length,
              })}
          </div>

          {error && <div className={styles.error}>{error}</div>}
        </div>
      )}
      <ManagerList
        count={editor.spaces.length}
        emptyLabel={t("spaceManager.empty")}
        isHidden={isEditing}
      >
        {editor.spaces.map((space) => (
          <ManagerListItem
            key={space.id}
            name={space.name}
            id={space.id}
            description={space.description}
            isHighlighted={highlightedIds?.includes(space.id)}
            onClick={() => editor.openEditor(space)}
          />
        ))}
      </ManagerList>
    </Modal>
  );
};

export default SpaceManager;
