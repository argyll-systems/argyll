import { fireEvent, render, screen } from "@testing-library/react";
import ManagerListItem from "./ManagerListItem";

describe("ManagerListItem", () => {
  test("shows the name, ID, and description", () => {
    render(
      <ManagerListItem
        name="Risk"
        id="risk"
        description="Risk steps"
        onClick={jest.fn()}
      />
    );
    expect(
      screen.getByRole("button", { name: "Risk (risk) Risk steps" })
    ).toBeInTheDocument();
    expect(screen.getByText("Risk")).toHaveClass("name");
  });

  test("keeps the description line when the description is empty", () => {
    render(<ManagerListItem name="risk_score" onClick={jest.fn()} />);
    const button = screen.getByRole("button", { name: "risk_score" });
    expect(button.firstElementChild?.children).toHaveLength(2);
  });

  test("calls onClick", () => {
    const onClick = jest.fn();
    render(<ManagerListItem name="Risk" onClick={onClick} />);
    fireEvent.click(screen.getByRole("button"));
    expect(onClick).toHaveBeenCalled();
  });

  test("scrolls to a highlighted row", () => {
    const scrollIntoView = jest.fn();
    HTMLElement.prototype.scrollIntoView = scrollIntoView;
    const { rerender } = render(
      <ManagerListItem name="Risk" onClick={jest.fn()} />
    );
    expect(screen.getByRole("button")).not.toHaveClass("highlighted");
    expect(scrollIntoView).not.toHaveBeenCalled();

    rerender(<ManagerListItem name="Risk" onClick={jest.fn()} isHighlighted />);
    expect(screen.getByRole("button")).toHaveClass("highlighted");
    expect(scrollIntoView).toHaveBeenCalledTimes(1);
  });

  test("scrolls to the first of several highlighted rows", () => {
    const scrollIntoView = jest.fn();
    HTMLElement.prototype.scrollIntoView = scrollIntoView;
    render(
      <>
        <ManagerListItem name="Risk" onClick={jest.fn()} />
        <ManagerListItem name="Sales" onClick={jest.fn()} isHighlighted />
        <ManagerListItem name="Tax" onClick={jest.fn()} isHighlighted />
      </>
    );
    expect(scrollIntoView.mock.contexts).toEqual([
      screen.getByRole("button", { name: /Sales/ }),
    ]);
  });

  test("renders trailing content", () => {
    render(
      <ManagerListItem name="Total" onClick={jest.fn()}>
        <span>42</span>
      </ManagerListItem>
    );
    expect(screen.getByText("42")).toBeInTheDocument();
  });
});
