import React from "react";
import ManagerList from "@/app/components/molecules/ManagerList";
import ManagerListItem from "@/app/components/molecules/ManagerListItem";
import Modal from "@/app/components/molecules/Modal";
import ValuePreview from "@/app/components/molecules/ValuePreview";
import { useT } from "@/app/i18n";
import { useWatchedFeeds } from "@/app/store/flowStore";
import { IconFeed } from "@/utils/iconRegistry";
import FeedManagerForm from "./FeedManagerForm";
import { FeedEditor, useFeedEditor } from "./useFeedEditor";
import styles from "@/app/styles/components/manager.module.css";
import feedStyles from "./FeedManager.module.css";

interface FeedManagerProps {
  isOpen: boolean;
  onClose: () => void;
  feedId?: string;
  highlightedIds?: string[];
}

const titleKey = (isEditing: boolean, editingId: string | null): string => {
  if (!isEditing) return "feedManager.title";
  return editingId ? "feedManager.updateTitle" : "feedManager.createTitle";
};

interface FeedManagerFooterProps {
  editor: FeedEditor;
}

const FeedManagerFooter: React.FC<FeedManagerFooterProps> = ({ editor }) => {
  const t = useT();
  const { canSave, editingId, handleClose, isDirty, isEditing, isSaving } =
    editor;

  if (!isEditing) {
    return (
      <>
        <button
          type="button"
          className={styles.buttonPrimary}
          onClick={() => editor.openEditor()}
        >
          {t("feedManager.new")}
        </button>
        <button type="button" className={styles.button} onClick={handleClose}>
          {t("feedManager.close")}
        </button>
      </>
    );
  }

  return (
    <>
      {editingId && (
        <button
          type="button"
          className={styles.buttonDanger}
          onClick={() => void editor.handleDelete()}
          disabled={isSaving}
        >
          {t("feedManager.delete")}
        </button>
      )}
      <div className={styles.footerActions}>
        <button type="button" className={styles.button} onClick={handleClose}>
          {isDirty ? t("feedManager.cancel") : t("feedManager.close")}
        </button>
        <button
          type="button"
          className={styles.buttonPrimary}
          onClick={() => void editor.handleSave()}
          disabled={!canSave}
        >
          {t("feedManager.save")}
        </button>
      </div>
    </>
  );
};

const FeedManager: React.FC<FeedManagerProps> = ({
  isOpen,
  onClose,
  feedId,
  highlightedIds,
}) => {
  const t = useT();
  const editor = useFeedEditor(onClose, feedId);
  const { editingId, error, feeds, isEditing } = editor;
  const watchedFeeds = useWatchedFeeds();
  const errorLine = error && <div className={styles.error}>{error}</div>;

  return (
    <Modal
      isOpen={isOpen}
      onClose={editor.handleClose}
      title={t(titleKey(isEditing, editingId))}
      width={760}
      footer={<FeedManagerFooter editor={editor} />}
    >
      {isEditing && (
        <div className={styles.editor}>
          <FeedManagerForm editor={editor} />
          {errorLine}
        </div>
      )}
      <ManagerList
        count={feeds.length}
        emptyLabel={t("feedManager.empty")}
        isHidden={isEditing}
      >
        <div className={feedStyles.table}>
          <div className={feedStyles.header}>
            <span className={styles.label}>{t("feedManager.nameLabel")}</span>
            <span className={styles.label}>
              {t("feedManager.currentValueLabel")}
            </span>
          </div>
          {feeds.map((feed) => (
            <ManagerListItem
              key={feed.id}
              name={feed.name}
              id={feed.id}
              description={feed.description}
              className={feedStyles.row}
              isHighlighted={highlightedIds?.includes(feed.id)}
              onClick={() => editor.openEditor(feed)}
            >
              {feed.id in watchedFeeds ? (
                <ValuePreview
                  title={t("feedManager.currentValueLabel")}
                  value={watchedFeeds[feed.id].value}
                  icon={<IconFeed />}
                />
              ) : (
                <span />
              )}
            </ManagerListItem>
          ))}
        </div>
        {errorLine}
      </ManagerList>
    </Modal>
  );
};

export default FeedManager;
