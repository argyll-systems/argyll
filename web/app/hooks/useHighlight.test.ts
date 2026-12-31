import { act, fireEvent, renderHook } from "@testing-library/react";
import { useHighlight } from "./useHighlight";

const ROW = "<button></button>";
const VIEW_CONTROL = '<div class="react-flow__panel"><button></button></div>';
const TEXT_FIELD = "<textarea></textarea>";

const press = (key: string) => (el: Element) => fireEvent.keyDown(el, { key });

describe("useHighlight", () => {
  afterEach(() => {
    document.body.innerHTML = "";
  });

  test.each<[string, string, (el: Element) => void, string[]]>([
    ["a click cancels", ROW, fireEvent.click, []],
    ["Enter cancels", ROW, press("Enter"), []],
    ["Escape cancels", ROW, press("Escape"), []],
    ["an arrow key cancels", ROW, press("ArrowDown"), []],
    ["End cancels", ROW, press("End"), []],
    ["a shortcut key cancels", ROW, press("/"), []],
    ["Tab keeps", ROW, press("Tab"), ["a"]],
    ["a view control click keeps", VIEW_CONTROL, fireEvent.click, ["a"]],
    ["Enter on a view control keeps", VIEW_CONTROL, press("Enter"), ["a"]],
    ["Escape on a view control cancels", VIEW_CONTROL, press("Escape"), []],
    ["typing keeps", TEXT_FIELD, press("a"), ["a"]],
    ["an arrow key in a text field keeps", TEXT_FIELD, press("ArrowUp"), ["a"]],
    ["Enter in a text field cancels", TEXT_FIELD, press("Enter"), []],
  ])("%s the highlight", (_name, html, interact, expected) => {
    document.body.innerHTML = html;
    const target = document.querySelector("button, textarea")!;
    target.addEventListener("click", (e) => e.stopPropagation());
    const { result } = renderHook(() => useHighlight());

    act(() => result.current.setHighlightedIds(["a"]));
    act(() => interact(target));

    expect(result.current.highlightedIds).toEqual(expected);
  });
});
