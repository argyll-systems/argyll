import React from "react";
import { fireEvent, render, screen } from "@testing-library/react";
import { handleArrowFocus } from "./arrowFocus";

const ROW_HEIGHT = 10;
const PAGE_HEIGHT = 35;

const List: React.FC<{ children?: React.ReactNode }> = ({ children }) => (
  <div onKeyDown={handleArrowFocus}>
    {Array.from({ length: 10 }, (_, idx) => (
      <button key={idx} data-arrow-focus-item="true">
        {idx}
      </button>
    ))}
    {children}
  </div>
);

describe("handleArrowFocus", () => {
  beforeEach(() => {
    jest
      .spyOn(HTMLElement.prototype, "clientHeight", "get")
      .mockReturnValue(PAGE_HEIGHT);
    jest
      .spyOn(HTMLElement.prototype, "getBoundingClientRect")
      .mockImplementation(function (this: HTMLElement) {
        const top = Number(this.textContent) * ROW_HEIGHT;
        return { top, bottom: top + ROW_HEIGHT } as DOMRect;
      });
  });

  afterEach(() => jest.restoreAllMocks());

  test.each([
    ["ArrowDown", 4, 5],
    ["ArrowDown", 9, 9],
    ["ArrowUp", 4, 3],
    ["ArrowUp", 0, 0],
    ["Home", 4, 0],
    ["End", 4, 9],
    ["PageDown", 4, 6],
    ["PageDown", 8, 9],
    ["PageUp", 4, 2],
    ["PageUp", 1, 0],
    ["a", 4, 4],
  ])("%s moves from row %i to row %i", (key, from, to) => {
    render(<List />);
    const row = screen.getByRole("button", { name: `${from}` });
    row.focus();

    const isUnhandled = fireEvent.keyDown(row, { key });

    expect(screen.getByRole("button", { name: `${to}` })).toHaveFocus();
    expect(isUnhandled).toBe(from === to);
  });

  test("scrolls only as far as the focused row needs", () => {
    const focus = jest.spyOn(HTMLElement.prototype, "focus");
    const scroll = jest.spyOn(Element.prototype, "scrollIntoView");
    render(<List />);
    const row = screen.getByRole("button", { name: "4" });
    row.focus();
    fireEvent.keyDown(row, { key: "ArrowDown" });

    expect(focus).toHaveBeenLastCalledWith({ preventScroll: true });
    expect(scroll.mock.contexts).toEqual([
      screen.getByRole("button", { name: "5" }),
    ]);
    expect(scroll).toHaveBeenCalledWith({ block: "nearest" });
  });

  test.each(["Home", "End"])("%s in a text field moves its caret", (key) => {
    render(
      <List>
        <input data-arrow-focus-item="true" />
      </List>
    );
    const field = screen.getByRole("textbox");
    field.focus();

    expect(fireEvent.keyDown(field, { key })).toBe(true);
    expect(field).toHaveFocus();
  });
});
