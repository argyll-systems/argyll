import { fireEvent, render, screen } from "@testing-library/react";
import StepPredicate from "./StepPredicate";
import { argyllExpression, Step, SCRIPT_LANGUAGE_ARGYLL } from "@/app/api";
import { t } from "@/app/testUtils/i18n";

describe("StepPredicate", () => {
  const createStep = (predicateScript?: string): Step => ({
    id: "step-1",
    name: "Test Step",
    type: "service",
    attributes: {},

    http: {
      endpoint: "http://localhost:8080/test",
      timeout: 5000,
    },
    predicate: predicateScript ? argyllExpression(predicateScript) : undefined,
  });

  test("renders predicate with its language", () => {
    const step = createStep("temperature > 100");
    const { container } = render(<StepPredicate step={step} />);

    fireEvent.mouseOver(screen.getByText("temperature > 100"));
    expect(
      screen.getByText((content) =>
        content.startsWith(
          t("stepPredicate.title", { language: SCRIPT_LANGUAGE_ARGYLL })
        )
      )
    ).toBeInTheDocument();
    expect(container.querySelector(".step-endpoint")?.textContent).toBe(
      "temperature > 100"
    );
    expect(container.querySelector(".step-type-icon")).toBeInTheDocument();
  });

  test("does not render when predicate is undefined", () => {
    const step = createStep();
    const { container } = render(<StepPredicate step={step} />);

    expect(container.firstChild).toBeNull();
  });

  test("renders complex predicate expression", () => {
    const step = createStep("temperature > 50 && humidity < 80");
    const { container } = render(<StepPredicate step={step} />);

    expect(container.querySelector(".step-endpoint")?.textContent).toBe(
      "temperature > 50 && humidity < 80"
    );
  });

  test("collapses a multi-line predicate onto one line", () => {
    const step = createStep("temperature > 50\n\t&& humidity     < 80");
    const { container } = render(<StepPredicate step={step} />);

    expect(container.querySelector(".step-endpoint")?.textContent).toBe(
      "temperature > 50 && humidity < 80"
    );
  });

  test("keeps an ArgEx predicate intact", () => {
    const step = createStep('tags[0] == "domain:payments"');
    const { container } = render(<StepPredicate step={step} />);

    expect(container.querySelector(".step-endpoint")?.textContent).toBe(
      'tags[0] == "domain:payments"'
    );
  });
});
