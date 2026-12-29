import {
  render,
  screen,
  fireEvent,
  waitFor,
  act,
} from "@testing-library/react";
import Tooltip from "./Tooltip";

describe("Tooltip", () => {
  afterEach(() => jest.restoreAllMocks());
  test("renders trigger element", () => {
    render(
      <Tooltip trigger={<button>Hover me</button>}>
        <div>Tooltip content</div>
      </Tooltip>
    );

    expect(screen.getByText("Hover me")).toBeInTheDocument();
  });

  test("hides an ancestor's native title over its trigger", () => {
    render(
      <div title="ancestor hint">
        <Tooltip trigger={<button>Hover me</button>}>
          <div>Tooltip content</div>
        </Tooltip>
      </div>
    );

    expect(screen.getByText("Hover me").closest("[title]")).toHaveAttribute(
      "title",
      ""
    );
  });

  test("does not show tooltip initially", () => {
    render(
      <Tooltip trigger={<button>Hover me</button>}>
        <div>Tooltip content</div>
      </Tooltip>
    );

    const tooltip = document.querySelector(".portal");
    expect(tooltip).not.toBeInTheDocument();
  });

  test("shows tooltip on mouse enter", () => {
    render(
      <Tooltip trigger={<button>Hover me</button>}>
        <div>Tooltip content</div>
      </Tooltip>
    );

    const trigger = screen.getByText("Hover me").parentElement;
    fireEvent.mouseEnter(trigger!);

    const tooltip = document.querySelector(".portal");
    expect(tooltip).toBeInTheDocument();
  });

  test("hides tooltip on mouse leave", () => {
    render(
      <Tooltip trigger={<button>Hover me</button>}>
        <div>Tooltip content</div>
      </Tooltip>
    );

    const trigger = screen.getByText("Hover me").parentElement;
    fireEvent.mouseEnter(trigger!);
    fireEvent.mouseLeave(trigger!);

    const tooltip = document.querySelector(".portal");
    expect(tooltip).not.toBeInTheDocument();
  });

  test("renders tooltip content", () => {
    render(
      <Tooltip trigger={<button>Hover me</button>}>
        <div>Tooltip content</div>
      </Tooltip>
    );

    fireEvent.mouseOver(screen.getByRole("button"));
    expect(screen.getByText("Tooltip content")).toBeInTheDocument();
  });

  test("positions tooltip using fixed positioning", () => {
    render(
      <Tooltip trigger={<button>Hover me</button>}>
        <div>Tooltip content</div>
      </Tooltip>
    );

    const trigger = screen.getByText("Hover me").parentElement;
    fireEvent.mouseEnter(trigger!);

    const tooltip = document.querySelector(".portal") as HTMLElement;
    expect(tooltip?.style.position).toBe("fixed");
  });

  test.each([
    { left: 20, expected: 20, alignRight: false },
    {
      left: window.innerWidth - 30,
      expected: window.innerWidth - 210,
      alignRight: true,
    },
    {
      left: window.innerWidth - 10,
      expected: window.innerWidth - 200,
      alignRight: true,
    },
    { left: -10, expected: 0, alignRight: false },
  ])(
    "keeps the tooltip in view at x=$left",
    ({ left, expected, alignRight }) => {
      render(
        <Tooltip trigger={<button>Hover me</button>}>
          <div>Details</div>
        </Tooltip>
      );
      const trigger = screen.getByRole("button").parentElement!;
      jest
        .spyOn(trigger, "getBoundingClientRect")
        .mockReturnValue(new DOMRect(left, 20, 20, 20));
      jest
        .spyOn(HTMLElement.prototype, "getBoundingClientRect")
        .mockReturnValue(new DOMRect(0, 0, 200, 60));

      fireEvent.mouseEnter(trigger);
      const tooltip = screen.getByText("Details").parentElement!;
      expect(tooltip.style.left).toBe(`${expected}px`);
      expect(tooltip.classList.contains("alignRight")).toBe(alignRight);
    }
  );

  test.each([
    { height: 100, side: "below" },
    { height: 180, side: "above" },
  ])("places a $height px tooltip $side", ({ height, side }) => {
    render(
      <Tooltip trigger={<button>Hover me</button>}>
        <div>Usage table</div>
      </Tooltip>
    );
    const trigger = screen.getByRole("button").parentElement!;
    jest
      .spyOn(trigger, "getBoundingClientRect")
      .mockReturnValue(new DOMRect(0, window.innerHeight - 170, 20, 30));
    jest
      .spyOn(HTMLElement.prototype, "getBoundingClientRect")
      .mockReturnValue(new DOMRect(0, 0, 100, height));

    fireEvent.mouseEnter(trigger);
    const tooltip = screen.getByText("Usage table").parentElement!;
    expect(tooltip).toHaveClass(side);
  });

  test("listens for hideTooltips custom event", () => {
    const addEventListenerSpy = jest.spyOn(document, "addEventListener");

    render(
      <Tooltip trigger={<button>Hover me</button>}>
        <div>Tooltip content</div>
      </Tooltip>
    );

    expect(addEventListenerSpy).not.toHaveBeenCalledWith(
      "hideTooltips",
      expect.any(Function)
    );
    fireEvent.mouseOver(screen.getByRole("button"));
    expect(addEventListenerSpy).toHaveBeenCalledWith(
      "hideTooltips",
      expect.any(Function)
    );

    const remove = jest.spyOn(document, "removeEventListener");
    fireEvent.mouseLeave(screen.getByRole("button"));
    expect(remove).toHaveBeenCalledWith("hideTooltips", expect.any(Function));
    expect(screen.queryByText("Tooltip content")).not.toBeInTheDocument();
    addEventListenerSpy.mockRestore();
  });

  test("creates portal in document body", () => {
    render(
      <Tooltip trigger={<button>Hover me</button>}>
        <div>Tooltip content</div>
      </Tooltip>
    );

    fireEvent.mouseOver(screen.getByRole("button"));
    const portalInBody = document.body.querySelector(".portal");
    expect(portalInBody).toBeInTheDocument();
  });

  test("cleans up event listener on unmount", () => {
    const { unmount } = render(
      <Tooltip trigger={<button>Hover me</button>}>
        <div>Tooltip content</div>
      </Tooltip>
    );

    fireEvent.mouseOver(screen.getByRole("button"));
    const removeEventListenerSpy = jest.spyOn(document, "removeEventListener");
    unmount();

    expect(removeEventListenerSpy).toHaveBeenCalledWith(
      "hideTooltips",
      expect.any(Function)
    );

    removeEventListenerSpy.mockRestore();
  });

  test("hides tooltip when hideTooltips event is dispatched", async () => {
    render(
      <Tooltip trigger={<button>Hover me</button>}>
        <div>Tooltip content</div>
      </Tooltip>
    );

    const trigger = screen.getByText("Hover me").parentElement;
    fireEvent.mouseEnter(trigger!);

    const tooltip = document.querySelector(".portal");
    expect(tooltip).toBeInTheDocument();

    // Dispatch hideTooltips event
    const event = new Event("hideTooltips");
    await act(async () => {
      document.dispatchEvent(event);
    });

    await waitFor(() => {
      expect(tooltip).not.toBeInTheDocument();
    });
  });

  test("shows inside an enclosing dialog, above the page", () => {
    render(
      <dialog open>
        <Tooltip trigger={<button>Hover me</button>}>
          <div>Tooltip content</div>
        </Tooltip>
      </dialog>
    );

    fireEvent.mouseEnter(screen.getByText("Hover me").parentElement!);
    expect(
      screen.getByText("Tooltip content").closest("dialog")
    ).not.toBeNull();
  });

  test("hides an outer tooltip while a nested trigger is hovered", () => {
    render(
      <Tooltip
        trigger={
          <div>
            Row
            <Tooltip trigger={<span>Icon</span>}>
              <div>Inner content</div>
            </Tooltip>
          </div>
        }
      >
        <div>Outer content</div>
      </Tooltip>
    );

    fireEvent.mouseOver(screen.getByText("Row"));
    expect(screen.getByText("Outer content")).toBeInTheDocument();

    fireEvent.mouseOver(screen.getByText("Icon"));
    expect(screen.queryByText("Outer content")).not.toBeInTheDocument();
    expect(screen.getByText("Inner content")).toBeInTheDocument();

    fireEvent.mouseOver(screen.getByText("Row"));
    expect(screen.getByText("Outer content")).toBeInTheDocument();

    fireEvent.mouseOver(screen.getByText("Inner content"));
    expect(screen.getByText("Outer content")).toBeInTheDocument();
  });
});
