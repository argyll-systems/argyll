import { fireEvent, render, screen } from "@testing-library/react";
import ManagerListItem from "@/app/components/molecules/ManagerListItem";
import ManagerList from "./ManagerList";

const list = (names: string[], isHidden = false) => (
  <>
    <ManagerList count={names.length} emptyLabel="None" isHidden={isHidden}>
      {names.map((name) => (
        <ManagerListItem key={name} name={name} onClick={jest.fn()} />
      ))}
    </ManagerList>
    <button>Close</button>
  </>
);

const row = (name: string) => screen.getByRole("button", { name });

describe("ManagerList", () => {
  test("shows the empty label without rows", () => {
    render(list([]));
    expect(screen.getByText("None")).toBeInTheDocument();
  });

  test("arrow keys move between rows", () => {
    render(list(["a", "b"]));
    row("a").focus();
    fireEvent.keyDown(row("a"), { key: "ArrowDown" });
    expect(row("b")).toHaveFocus();
  });

  test("returns focus to the opened row", () => {
    const { rerender } = render(list(["a", "b", "c"]));
    row("b").focus();
    rerender(list(["a", "b", "c"], true));
    expect(screen.queryByRole("button", { name: "b" })).toBeNull();

    rerender(list(["a", "b", "c"]));
    expect(row("b")).toHaveFocus();
  });

  test.each([
    ["b", "c"],
    ["c", "b"],
  ])("focuses a neighbor once row %s is gone", (removed, next) => {
    const names = ["a", "b", "c"];
    const { rerender } = render(list(names));
    row(removed).focus();
    rerender(list(names.filter((name) => name !== removed)));
    expect(row(next)).toHaveFocus();
  });

  test("leaves focus outside the list alone", () => {
    const { rerender } = render(list(["a", "b"]));
    row("Close").focus();
    rerender(list(["a"]));
    expect(row("Close")).toHaveFocus();
  });
});
