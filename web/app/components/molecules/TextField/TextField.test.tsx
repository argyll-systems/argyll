import { fireEvent, render, screen } from "@testing-library/react";
import TextField from "./TextField";

describe("TextField", () => {
  test("renders its icon beside the input", () => {
    render(<TextField aria-label="Name" icon={<svg data-testid="icon" />} />);

    expect(screen.getByTestId("icon")).toBeInTheDocument();
    expect(screen.getByRole("textbox", { name: "Name" })).toBeInTheDocument();
  });

  test("renders without an icon", () => {
    const { container } = render(<TextField aria-label="Name" />);

    expect(container.querySelector(".icon")).toBeNull();
  });

  test("passes input props through", () => {
    const onChange = jest.fn();
    render(<TextField aria-label="Name" value="a" onChange={onChange} />);

    fireEvent.change(screen.getByRole("textbox"), { target: { value: "b" } });

    expect(onChange).toHaveBeenCalled();
  });

  test("marks an invalid value", () => {
    render(<TextField aria-label="Name" isInvalid />);

    expect(screen.getByRole("textbox")).toHaveClass("invalid");
  });

  test("puts className on the field", () => {
    const { container } = render(
      <TextField aria-label="Name" className="custom" />
    );

    expect(container.firstChild).toHaveClass("field", "custom");
  });

  test("flattens into a segment", () => {
    const { container } = render(<TextField aria-label="Name" isSegment />);

    expect(container.firstChild).toHaveClass("field", "segment");
  });

  test("renders trailing content after the input", () => {
    render(
      <TextField aria-label="Name">
        <button type="button">Go</button>
      </TextField>
    );

    expect(screen.getByRole("textbox").nextElementSibling).toContainElement(
      screen.getByRole("button", { name: "Go" })
    );
  });
});
