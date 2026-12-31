import React from "react";
import { isTextField } from "./domUtils";

const FOCUS_ITEM_SELECTOR =
  '[data-arrow-focus-item="true"]:not([aria-disabled="true"])';
const CARET_KEYS = new Set(["Home", "End"]);

export const findFocusItems = (scope: HTMLElement) =>
  Array.from(scope.querySelectorAll<HTMLElement>(FOCUS_ITEM_SELECTOR));

export const focusItem = (item?: HTMLElement) => {
  item?.focus({ preventScroll: true });
  item?.scrollIntoView({ block: "nearest" });
};

const spanOf = (from: HTMLElement, to: HTMLElement) =>
  to.getBoundingClientRect().bottom - from.getBoundingClientRect().top;

const findNextIdx = (
  key: string,
  items: HTMLElement[],
  idx: number,
  pageHeight: number
) => {
  const active = items[idx];
  switch (key) {
    case "ArrowDown":
      return Math.min(idx + 1, items.length - 1);
    case "ArrowUp":
      return Math.max(idx - 1, 0);
    case "Home":
      return 0;
    case "End":
      return items.length - 1;
    case "PageDown":
      return items.findLastIndex((item) => spanOf(active, item) <= pageHeight);
    case "PageUp":
      return items.findIndex((item) => spanOf(item, active) <= pageHeight);
    default:
      return idx;
  }
};

export const handleArrowFocus = (e: React.KeyboardEvent<HTMLElement>) => {
  const scope = e.currentTarget;
  const active = e.target as HTMLElement;
  if (CARET_KEYS.has(e.key) && isTextField(active)) return;

  const items = findFocusItems(scope);
  const currentIdx = items.indexOf(active);
  if (currentIdx < 0) return;

  const nextIdx = findNextIdx(e.key, items, currentIdx, scope.clientHeight);
  if (nextIdx === currentIdx) return;
  e.preventDefault();
  focusItem(items[nextIdx]);
};
