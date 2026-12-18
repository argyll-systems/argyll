import { fireEvent, render, screen } from "@testing-library/react";
import ChipButton from "./ChipButton";

describe("ChipButton", () => {
  test("shows its text in full on hover and acts on click", () => {
    const onClick = jest.fn();
    render(
      <ChipButton icon={<span>Match</span>} onClick={onClick}>
        where value &lt; 10
      </ChipButton>
    );

    const chip = screen.getByRole("button", { name: "where value < 10" });
    expect(chip).toContainElement(screen.getByText("Match"));
    expect(chip).toHaveAttribute("title", "where value < 10");
    fireEvent.click(chip);
    expect(onClick).toHaveBeenCalled();
  });
});
