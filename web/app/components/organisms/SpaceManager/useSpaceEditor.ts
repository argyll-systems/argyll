import React from "react";
import { Space } from "@/app/api";
import { useSpaces } from "@/app/store/flowStore";
import {
  describeQBE,
  emptyDraft,
  hasQBE,
  isCurrentPreview,
  isDetailsValid,
  isDraftValid,
  isQBEValid,
  REVIEW_STEP,
  SpaceDraft,
  suggestedId,
  suggestedName,
  toDraft,
  toSpace,
} from "./spaceManagerUtils";
import { useSpaceActions } from "./useSpaceActions";
import { useSpacePreview } from "./useSpacePreview";

export type SpaceEditor = ReturnType<typeof useSpaceEditor>;

export const useSpaceEditor = (onClose: () => void) => {
  const spaces = useSpaces();
  const [draft, setDraft] = React.useState<SpaceDraft>(emptyDraft);
  const [editingId, setEditingId] = React.useState<string | null>(null);
  const [editorStep, setEditorStep] = React.useState(0);
  const [isEditing, setEditing] = React.useState(false);
  const [initialData, setInitialData] = React.useState(() =>
    JSON.stringify(toSpace(draft))
  );
  const [error, setError] = React.useState<string | null>(null);

  const { clearPreview, preview } = useSpacePreview({
    draft,
    isEditing,
    setError,
  });

  const space = toSpace(draft);
  const currentPreview = isCurrentPreview(preview, draft) ? preview : null;
  const isDirty = JSON.stringify(space) !== initialData;

  const clearEditor = () => {
    setDraft(emptyDraft());
    setEditingId(null);
    setEditorStep(0);
    clearPreview();
    setError(null);
    setEditing(false);
  };

  const handleClose = () => {
    clearEditor();
    onClose();
  };

  const { handleDelete, handleSave, saving } = useSpaceActions({
    editingId,
    onDeleted: clearEditor,
    onSaved: handleClose,
    setError,
    space,
  });

  const openEditor = (existing?: Space) => {
    const nextDraft = existing ? toDraft(existing) : emptyDraft();
    setDraft(nextDraft);
    setInitialData(JSON.stringify(toSpace(nextDraft)));
    setEditingId(existing?.id ?? null);
    setEditorStep(nextDraft.scriptMode ? REVIEW_STEP : 0);
    clearPreview();
    setError(null);
    setEditing(true);
  };

  const patchDraft = (patch: Partial<SpaceDraft>) => {
    setDraft((prev) => ({ ...prev, ...patch }));
  };

  const handleEditScript = () => {
    const selector = currentPreview?.space.selector.source;
    if (hasQBE(draft) && !selector) return;
    setDraft((prev) => ({
      ...prev,
      qbe: [],
      selector: selector ?? prev.selector,
      scriptMode: true,
    }));
    setEditorStep(REVIEW_STEP);
  };

  const handleNext = () => {
    if (editorStep === 0 && editingId === null) {
      setDraft((prev) => ({
        ...prev,
        id: prev.id || suggestedId(prev.qbe),
        name: prev.name || suggestedName(prev.qbe),
      }));
    }
    setEditorStep((prev) => prev + 1);
  };

  return {
    canSave: !saving && isDraftValid(draft) && isDirty,
    currentPreview,
    draft,
    editingId,
    editorStep,
    error,
    // Script mode skips the QBE builder, so Details is its first step
    firstStep: draft.scriptMode ? 1 : 0,
    handleBack: () => setEditorStep((prev) => prev - 1),
    handleClose,
    handleDelete,
    handleEditScript,
    handleNext,
    handleSave,
    hasQBE: hasQBE(draft),
    hasValidDetails: isDetailsValid(draft),
    hasValidQBE: isQBEValid(draft),
    isDirty,
    isEditing,
    openEditor,
    patchDraft,
    reviewSelector: draft.scriptMode
      ? draft.selector
      : currentPreview?.space.selector.source,
    saving,
    selectorDescription: describeQBE(draft.qbe),
    spaces,
  };
};
