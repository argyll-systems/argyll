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

  test("marks a highlighted row for autofocus", () => {
    render(
      <>
        <ManagerListItem name="Risk" onClick={jest.fn()} />
        <ManagerListItem name="Sales" onClick={jest.fn()} isHighlighted />
      </>
    );
    const [plain, highlighted] = screen.getAllByRole("button");
    expect(plain).not.toHaveClass("highlighted");
    expect(plain).not.toHaveAttribute("autofocus");
    expect(highlighted).toHaveClass("highlighted");
    expect(highlighted).toHaveAttribute("autofocus");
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
