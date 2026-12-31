import React from "react";
import { useUI } from "@/app/contexts/UIContext";
import { useAnchoredList } from "@/app/hooks/useAnchoredList";
import { useCancelHighlight } from "@/app/hooks/useCancelHighlight";
import { useChatAction } from "@/app/hooks/useChatAction";
import useDropdown from "@/app/hooks/useDropdown";
import { useSpaces } from "@/app/store/flowStore";
import { IconFeed, IconSchema, IconSpace } from "@/utils/iconRegistry";

export type CatalogManager = "spaces" | "feeds" | "schemas";

interface CatalogTarget {
  manager: CatalogManager;
  id?: string;
  highlightedIds?: string[];
}

export const CATALOG_ITEMS = [
  { value: "spaces", labelKey: "spaceManager.title", Icon: IconSpace },
  { value: "feeds", labelKey: "feedManager.title", Icon: IconFeed },
  { value: "schemas", labelKey: "schemaManager.title", Icon: IconSchema },
] as const;

export const useCatalogMenu = () => {
  const spaces = useSpaces();
  const { spaceId, setSpaceId } = useUI();
  const [target, setTarget] = React.useState<CatalogTarget | null>(null);
  const [serial, setSerial] = React.useState(0);
  const openManager = (next: CatalogTarget) => {
    setTarget(next);
    setSerial((prev) => prev + 1);
  };
  const dropdown = useDropdown([...CATALOG_ITEMS], "", (value) =>
    openManager({ manager: value as CatalogManager })
  );

  const showIn = (manager: CatalogManager, ids: string[]) =>
    openManager(
      ids.length > 1
        ? { manager, highlightedIds: ids }
        : { manager, id: ids[0] }
    );

  const cancelHighlight = React.useCallback(
    () => setTarget((prev) => prev && { ...prev, highlightedIds: undefined }),
    []
  );
  useCancelHighlight(!!target?.highlightedIds, cancelHighlight);

  useChatAction({
    space: (ids) => {
      const [id] = ids;
      if (ids.length > 1) {
        showIn("spaces", ids);
      } else if (id !== spaceId && spaces.some((space) => space.id === id)) {
        setSpaceId(id);
      }
    },
    feed: (ids) => showIn("feeds", ids),
    schema: (ids) => showIn("schemas", ids),
  });
  const { open, setOpen, wrapperRef, selectValue } = dropdown;

  const listRef = React.useRef<HTMLDivElement>(null);
  useAnchoredList({
    isOpen: open,
    anchorRef: wrapperRef,
    listRef,
    align: "end",
  });

  const closeManager = () => setTarget(null);
  const toggleOpen = () => setOpen((isOpen) => !isOpen);

  return {
    ...dropdown,
    listRef,
    target,
    serial,
    selectManager: selectValue,
    closeManager,
    toggleOpen,
  };
};
