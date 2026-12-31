const TEXT_FIELDS = "input, textarea, [contenteditable='true']";

export const isTextField = (el: Element | null): boolean =>
  !!el?.matches(TEXT_FIELDS);
