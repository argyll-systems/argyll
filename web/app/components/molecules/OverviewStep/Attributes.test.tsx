import { fireEvent, render, screen } from "@testing-library/react";
import { useFlowStore } from "@/app/store/flowStore";
import { t } from "@/app/testUtils/i18n";
import Attributes from "./Attributes";
import { Step, AttributeRole } from "@/app/api";

describe("Attributes", () => {
  afterEach(() => {
    useFlowStore.setState({ schemas: [] });
  });

  test("renders attributes with arg markers", () => {
    const step: Step = {
      id: "step-1",
      name: "Test Step",
      type: "service",
      attributes: {
        input1: { role: AttributeRole.Required },
        output1: { role: AttributeRole.Output },
      },
      http: {
        endpoint: "http://test",
        timeout: 5000,
      },
    };

    const { container } = render(<Attributes step={step} />);

    expect(
      container.querySelector('[data-arg-name="input1"]')
    ).toBeInTheDocument();
    expect(
      container.querySelector('[data-arg-name="output1"]')
    ).toBeInTheDocument();
  });

  test("highlights focused attribute rows", () => {
    const step: Step = {
      id: "step-1",
      name: "Test Step",
      type: "service",
      attributes: {
        quantity: { role: AttributeRole.Required },
        total: { role: AttributeRole.Output },
      },
      http: {
        endpoint: "http://test",
        timeout: 5000,
      },
    };

    const { container } = render(
      <Attributes
        step={step}
        focusedAttributeName="quantity"
        linkedAttributes={new Set(["quantity"])}
      />
    );

    const focusedRow = container.querySelector('[data-arg-name="quantity"]');
    expect(focusedRow?.className).toContain("argItemFocused");
    expect(focusedRow?.className).toContain("argItemFocusedInput");
  });

  test("uses outward pulse for focused outputs", () => {
    const step: Step = {
      id: "step-1",
      name: "Test Step",
      type: "service",
      attributes: {
        quantity: { role: AttributeRole.Required },
        total: { role: AttributeRole.Output },
      },
      http: {
        endpoint: "http://test",
        timeout: 5000,
      },
    };

    const { container } = render(
      <Attributes
        step={step}
        focusedAttributeName="total"
        linkedAttributes={new Set(["total"])}
      />
    );

    const focusedRow = container.querySelector('[data-arg-name="total"]');
    expect(focusedRow?.className).toContain("argItemFocused");
    expect(focusedRow?.className).toContain("argItemFocusedOutput");
  });

  test("previews declared values", () => {
    const step: Step = {
      id: "step-1",
      name: "Test Step",
      type: "service",
      attributes: {
        input1: { role: AttributeRole.Required },
        opt1: { role: AttributeRole.Optional, optional: { default: "42" } },
        region: { role: AttributeRole.Const, const: { value: '"eu"' } },
        flow: { role: AttributeRole.Meta, meta: { key: "flow_id" } },
        total: { role: AttributeRole.Feed, feed: { id: "order-total" } },
      },
      http: {
        endpoint: "http://test",
        timeout: 5000,
      },
    };

    const { container } = render(<Attributes step={step} />);
    const preview = (name: string) =>
      container.querySelector(`[data-arg-name="${name}"] .argPreview`)
        ?.textContent;

    expect(preview("input1")).toBeUndefined();
    expect(preview("opt1")).toBe("42");
    expect(preview("region")).toBe('"eu"');
    expect(preview("flow")).toBe("flow_id");
    expect(preview("total")).toBe("order-total");
  });

  test("preview shows init value over default, plus deadline and mapping", () => {
    const step: Step = {
      id: "step-1",
      name: "Test Step",
      type: "service",
      attributes: {
        req: { role: AttributeRole.Required },
        opt: {
          role: AttributeRole.Optional,
          optional: {
            default: '"fallback"',
            deadline: 500,
            mapping: { name: "renamed" },
          },
        },
        out: { role: AttributeRole.Output },
      },
      http: { endpoint: "http://test", timeout: 5000 },
    };

    const { container } = render(
      <Attributes step={step} init={{ req: ["a"], opt: ["b"], out: ["x"] }} />
    );
    const preview = (name: string) =>
      container.querySelector(`[data-arg-name="${name}"] .argPreview`)
        ?.textContent;

    expect(preview("req")).toBe('["a"]');
    expect(preview("opt")).toBe('["b"] · 500 ms · renamed');
    expect(preview("out")).toBeUndefined();
  });

  test("preview flags a required input missing from init", () => {
    const step: Step = {
      id: "step-1",
      name: "Test Step",
      type: "service",
      attributes: { req: { role: AttributeRole.Required } },
      http: { endpoint: "http://test", timeout: 5000 },
    };

    const { container } = render(
      <Attributes step={step} init={{}} missingInit={new Set(["req"])} />
    );

    expect(container.querySelector(".argPreview")?.className).toContain(
      "argPreviewAbsent"
    );
    expect(
      screen.getAllByText(t("overviewStep.initMissing")).length
    ).toBeGreaterThan(0);
  });

  test("hovering a preview always shows its full value", () => {
    const step: Step = {
      id: "step-1",
      name: "Test Step",
      type: "service",
      attributes: {
        opt: { role: AttributeRole.Optional, optional: { default: "42" } },
      },
      http: { endpoint: "http://test", timeout: 5000 },
    };

    const { container } = render(<Attributes step={step} />);
    expect(document.querySelector(".visible")).not.toBeInTheDocument();

    fireEvent.mouseOver(container.querySelector(".argPreview")!);

    const tooltip = document.querySelector(".visible");
    expect(tooltip).toBeInTheDocument();
    expect(tooltip).toHaveTextContent("42");
  });

  test("tooltip pretty-prints the init value", () => {
    const step: Step = {
      id: "step-1",
      name: "Test Step",
      type: "service",
      attributes: { req: { role: AttributeRole.Required } },
      http: { endpoint: "http://test", timeout: 5000 },
    };

    const { container } = render(
      <Attributes step={step} init={{ req: [{ a: 1 }] }} />
    );
    fireEvent.mouseOver(container.querySelector(".argPreview")!);

    expect(document.querySelector(".visible .valueCode")?.textContent).toBe(
      '[\n  {\n    "a": 1\n  }\n]'
    );
  });

  test("hovering a row reports the attribute name", () => {
    const onHoverAttribute = jest.fn();
    const step: Step = {
      id: "step-1",
      name: "Test Step",
      type: "service",
      attributes: { req: { role: AttributeRole.Required } },
      http: { endpoint: "http://test", timeout: 5000 },
    };

    const { container } = render(
      <Attributes
        step={step}
        linkedAttributes={new Set(["req"])}
        onHoverAttribute={onHoverAttribute}
      />
    );
    const row = container.querySelector('[data-arg-name="req"]')!;

    fireEvent.mouseEnter(row);
    fireEvent.mouseLeave(row);

    expect(onHoverAttribute).toHaveBeenNthCalledWith(1, "req");
    expect(onHoverAttribute).toHaveBeenNthCalledWith(2, null);
  });

  test("hover is ignored for unlinked attributes and while dragging", () => {
    const onHoverAttribute = jest.fn();
    const step: Step = {
      id: "step-1",
      name: "Test Step",
      type: "service",
      attributes: {
        req: { role: AttributeRole.Required },
        lone: { role: AttributeRole.Required },
      },
      http: { endpoint: "http://test", timeout: 5000 },
    };

    const { container } = render(
      <Attributes
        step={step}
        linkedAttributes={new Set(["req"])}
        onHoverAttribute={onHoverAttribute}
      />
    );

    fireEvent.mouseEnter(container.querySelector('[data-arg-name="lone"]')!);
    fireEvent.mouseEnter(container.querySelector('[data-arg-name="req"]')!, {
      buttons: 1,
    });

    expect(onHoverAttribute).not.toHaveBeenCalled();
  });

  test("the hovered row does not pulse", () => {
    const step: Step = {
      id: "step-1",
      name: "Test Step",
      type: "service",
      attributes: { req: { role: AttributeRole.Required } },
      http: { endpoint: "http://test", timeout: 5000 },
    };

    const { container } = render(
      <Attributes
        step={step}
        focusedAttributeName="req"
        linkedAttributes={new Set(["req"])}
      />
    );
    const row = container.querySelector('[data-arg-name="req"]')!;
    expect(row.className).toContain("argItemFocused");

    fireEvent.mouseEnter(row);
    expect(row.className).not.toContain("argItemFocused");
  });

  test("shows a schema info icon after a typed attribute name", () => {
    useFlowStore.setState({
      schemas: [{ name: "input1", schema: { type: "number" } }],
    });
    const step: Step = {
      id: "step-1",
      name: "Test Step",
      type: "service",
      attributes: {
        input1: { role: AttributeRole.Required },
        output1: { role: AttributeRole.Output },
      },
      http: {
        endpoint: "http://test",
        timeout: 5000,
      },
    };

    render(<Attributes step={step} />);

    expect(
      screen.getAllByRole("img", { name: t("schemaManager.schemaLabel") })
    ).toHaveLength(1);
    expect(screen.getByText(/"type": "number"/)).toBeInTheDocument();
  });
});
