import { render, screen } from "@testing-library/react";
import StepSection from "./StepSection";

describe("StepSection", () => {
  test("renders content with its own and given classes", () => {
    render(
      <StepSection className="step-footer" data-testid="section">
        Content
      </StepSection>
    );
    const section = screen.getByTestId("section");
    expect(section).toHaveClass("section", "step-footer");
    expect(section).toHaveTextContent("Content");
  });
});
