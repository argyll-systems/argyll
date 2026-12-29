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

  test.each([
    [360000, "6m"],
    [500, "500ms"],
    [61500, "1m 1s 500ms"],
  ])(
    "keeps the optional deadline (%i ms) and mapping on their icons",
    (deadline, duration) => {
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
              deadline,
              mapping: {
                name: "renamed",
                selector: { language: "argyll", source: "value.id" },
              },
            },
          },
          out: {
            role: AttributeRole.Output,
            output: { mapping: { name: "result" } },
          },
        },
        http: { endpoint: "http://test", timeout: 5000 },
      };

      const { container } = render(
        <Attributes step={step} init={{ req: ["a"], opt: ["b"], out: ["x"] }} />
      );
      const preview = (name: string) =>
        container.querySelector(`[data-arg-name="${name}"] .argPreview`)
          ?.textContent;
      const labels = () =>
        [...document.querySelectorAll(".portal .label")].map(
          (label) => label.textContent
        );

      expect(preview("req")).toBe('["a"]');
      expect(preview("opt")).toBe('["b"]');
      const [clock, mapping, outMapping] =
        container.querySelectorAll(".modifierTrigger");
      fireEvent.mouseOver(clock);
      expect(document.querySelector(".portal")).toHaveTextContent(
        t("attribute.modifierDeadline")
      );
      expect(document.querySelector(".portal")).toHaveTextContent(duration);
      fireEvent.mouseLeave(clock);
      fireEvent.mouseOver(mapping);
      expect(labels()).toEqual([
        `${t("attribute.modifierMapping")}:`,
        `${t("attribute.mappedTo")}:`,
        `${t("attribute.mappedAs")}:`,
      ]);
      expect(document.querySelector(".portal")).toHaveTextContent("renamed");
      expect(document.querySelector(".portal .valueCode")).toHaveTextContent(
        "value.id"
      );
      fireEvent.mouseLeave(mapping);
      fireEvent.mouseOver(outMapping);
      expect(labels()).toEqual([
        `${t("attribute.modifierMapping")}:`,
        `${t("attribute.mappedFrom")}:`,
      ]);
      expect(preview("out")).toBeUndefined();
    }
  );

  test("collect and for each share a tooltip separate from mapping", () => {
    const step: Step = {
      id: "step-1",
      name: "Test Step",
      type: "service",
      attributes: {
        req: {
          role: AttributeRole.Required,
          required: {
            mapping: { name: "renamed" },
            collect: "all",
            for_each: true,
          },
        },
      },
      http: { endpoint: "http://test", timeout: 5000 },
    };
    const { container } = render(<Attributes step={step} />);
    expect(container.querySelector(".argPreview")).not.toBeInTheDocument();
    const [collect, mapping] = container.querySelectorAll(".modifierTrigger");
    fireEvent.mouseOver(mapping);
    expect(document.querySelector(".portal")).toHaveTextContent("renamed");
    fireEvent.mouseLeave(mapping);
    expect(collect.children).toHaveLength(2);
    fireEvent.mouseOver(collect.children[0]);
    const tooltip = document.querySelector(".portal");
    const sections = tooltip!.querySelectorAll(".section");
    expect(sections).toHaveLength(2);
    expect(sections[0].querySelector(".labelWithIcon")).toHaveTextContent(
      t("stepEditor.collectSelect")
    );
    expect(sections[0].querySelector(".value")).toHaveTextContent(
      t("stepEditor.collect.all")
    );
    expect(sections[1].querySelector(".labelWithIcon")).toHaveTextContent(
      t("attribute.modifierForEach")
    );
    expect(sections[1].querySelector(".value")).toHaveTextContent(
      t("attribute.modifierForEachHint")
    );
    fireEvent.mouseOver(collect.children[1]);
    expect(document.querySelector(".portal")).toBe(tooltip);
    fireEvent.mouseLeave(collect);
    expect(document.querySelector(".portal")).not.toBeInTheDocument();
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
    expect(document.querySelector(".portal")).not.toBeInTheDocument();

    fireEvent.mouseOver(container.querySelector(".argPreview")!);

    const tooltip = document.querySelector(".portal");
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

    expect(document.querySelector(".portal .valueCode")?.textContent).toBe(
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

  test("shows schema first and keeps the editing icons in field order", () => {
    useFlowStore.setState({
      schemas: [{ name: "input1", schema: { type: "number" } }],
    });
    const step: Step = {
      id: "step-1",
      name: "Test Step",
      type: "service",
      attributes: {
        input1: {
          role: AttributeRole.Optional,
          match: { language: "argyll", source: "value > 0" },
          optional: {
            collect: "last",
            deadline: 60000,
            mapping: { name: "amount" },
          },
        },
      },
      http: {
        endpoint: "http://test",
        timeout: 5000,
      },
    };

    const { container, rerender } = render(<Attributes step={step} />);
    const [schema, collect, match, clock, mapping] = container.querySelectorAll(
      ".argName > [data-tooltip]"
    );
    expect(schema).toContainElement(
      screen.getByRole("img", { name: t("schemaManager.schemaLabel") })
    );
    fireEvent.mouseOver(schema);
    expect(screen.getByText(/"type": "number"/)).toBeInTheDocument();
    fireEvent.mouseLeave(schema);
    fireEvent.mouseOver(collect);
    expect(document.querySelector(".portal")).toHaveTextContent(
      t("stepEditor.collect.last")
    );
    expect(document.querySelector(".portal")).not.toHaveTextContent(
      t("attribute.modifierForEach")
    );
    fireEvent.mouseLeave(collect);
    fireEvent.mouseOver(match);
    expect(document.querySelector(".portal")).toHaveTextContent("value > 0");
    fireEvent.mouseLeave(match);
    fireEvent.mouseOver(mapping);
    expect(document.querySelector(".portal")).toHaveTextContent("amount");
    fireEvent.mouseLeave(mapping);
    fireEvent.mouseOver(clock);
    expect(document.querySelector(".portal")).toHaveTextContent("1m");

    const input = step.attributes.input1;
    rerender(
      <Attributes
        step={{
          ...step,
          attributes: {
            input1: { ...input, optional: { ...input.optional, deadline: 0 } },
          },
        }}
      />
    );
    expect(document.querySelector(".portal")).not.toBeInTheDocument();
  });
});
