import { fireEvent, render, screen, within } from "@testing-library/react";
import { useFlowStore } from "@/app/store/flowStore";
import { t } from "@/app/testUtils/i18n";
import StepEditorAttributesSection from "./StepEditorAttributesSection";

describe("StepEditorAttributesSection", () => {
  const attributes = [
    {
      id: "request",
      role: "required" as const,
      name: "request",
    },
    {
      id: "result",
      role: "output" as const,
      name: "result",
    },
  ];
  const baseProps = {
    onAddAttribute: jest.fn(),
    attributes,
    flowInputOptions: [],
    flowOutputOptions: [],
    onRemoveAttribute: jest.fn(),
    stepType: "service" as const,
    handling: "standard" as const,
    onUpdateAttribute: jest.fn(),
  };

  const openSettings = (name: string) =>
    fireEvent.click(
      screen.getByRole("button", {
        name: `${t("stepEditor.attributeSettingsLabel")} ${name}`,
      })
    );

  const compensation = (name: string, passed: boolean) =>
    within(
      screen.getByRole("group", {
        name: `${t("stepEditor.compensatedAttributeLabel")} ${name}`,
      })
    ).getByRole("button", {
      name: t(
        passed ? "stepEditor.compensated.yes" : "stepEditor.compensated.no"
      ),
    });

  beforeEach(() => {
    jest.clearAllMocks();
    useFlowStore.setState({ feeds: [] });
  });

  afterEach(() => {
    useFlowStore.setState({ schemas: [] });
  });

  test("shows compensation toggles", () => {
    const { rerender } = render(<StepEditorAttributesSection {...baseProps} />);

    expect(
      screen.queryByRole("group", {
        name: `${t("stepEditor.compensatedAttributeLabel")} request`,
      })
    ).not.toBeInTheDocument();

    rerender(
      <StepEditorAttributesSection {...baseProps} handling="compensated" />
    );
    openSettings("request");
    fireEvent.click(compensation("request", true));

    expect(baseProps.onUpdateAttribute).toHaveBeenCalledWith(
      "request",
      "compensated",
      true
    );
  });

  test("fades only the chip strip edges with hidden content", () => {
    render(
      <StepEditorAttributesSection
        {...baseProps}
        attributes={[{ ...attributes[0], collect: "last" }]}
      />
    );
    const chip = screen.getByRole("button", {
      name: t("stepEditor.chip.collect", {
        mode: t("stepEditor.collect.last").toLowerCase(),
      }),
    });
    const strip = chip.parentElement!;
    Object.defineProperty(strip, "clientWidth", { value: 100 });
    Object.defineProperty(strip, "scrollWidth", {
      value: 200,
      configurable: true,
    });
    fireEvent.scroll(strip);
    expect(strip).not.toHaveAttribute("data-fade-left");
    expect(strip).toHaveAttribute("data-fade-right");
    fireEvent.scroll(strip, { target: { scrollLeft: 50 } });
    expect(strip).toHaveAttribute("data-fade-left");
    expect(strip).toHaveAttribute("data-fade-right");
    fireEvent.scroll(strip, { target: { scrollLeft: 100 } });
    expect(strip).toHaveAttribute("data-fade-left");
    expect(strip).not.toHaveAttribute("data-fade-right");
    Object.defineProperty(strip, "scrollWidth", { value: 100 });
    fireEvent.scroll(strip, { target: { scrollLeft: 0 } });
    expect(strip).not.toHaveAttribute("data-fade-left");
    expect(strip).not.toHaveAttribute("data-fade-right");
  });

  test("reveals focused chips and starts wide chips at their first character", () => {
    const script = "value.customer.address.postcode";
    render(
      <StepEditorAttributesSection
        {...baseProps}
        attributes={[{ ...attributes[0], matchScript: script }]}
      />
    );
    const chip = screen.getByRole("button", {
      name: t("stepEditor.chip.match", { script }),
    });
    chip.scrollIntoView = jest.fn();
    Object.defineProperty(chip.parentElement, "clientWidth", { value: 200 });
    chip.focus();
    expect(chip.scrollIntoView).toHaveBeenCalledWith({
      block: "nearest",
      inline: "nearest",
    });
    chip.blur();
    Object.defineProperty(chip, "offsetWidth", { value: 300 });
    chip.focus();
    expect(chip.scrollIntoView).toHaveBeenLastCalledWith({
      block: "nearest",
      inline: "start",
    });
  });

  test("summarizes set settings as chips", () => {
    render(
      <StepEditorAttributesSection
        {...baseProps}
        handling="compensated"
        attributes={[
          {
            id: "qty",
            role: "optional" as const,
            name: "qty",
            collect: "all",
            forEach: true,
            matchScript: "value < 10",
            defaultValue: "1",
            deadline: 60000,
            mappingName: "count",
            mappingScript: "count.n",
            compensated: true,
          },
          { id: "bare", role: "required" as const, name: "bare" },
        ]}
      />
    );

    const chips = [
      `${t("stepEditor.chip.collect", {
        mode: t("stepEditor.collect.all").toLowerCase(),
      })} · ${t("stepEditor.chip.forEach")}`,
      t("stepEditor.chip.match", { script: "value < 10" }),
      `${t("stepEditor.chip.mappingName", { name: "count" })} · ${t(
        "stepEditor.chip.mappingScript",
        { script: "count.n" }
      )}`,
      t("stepEditor.chip.compensated"),
    ];
    chips.forEach((name) =>
      expect(screen.getByRole("button", { name })).toBeInTheDocument()
    );
    const defaultChip = screen.getByRole("button", {
      name: new RegExp(
        `^${t("stepEditor.chip.default", { value: "1" })} · \\S`
      ),
    });
    expect(screen.queryByDisplayValue("1")).not.toBeInTheDocument();

    fireEvent.click(defaultChip);
    expect(screen.getByDisplayValue("1")).toHaveFocus();
  });

  test.each([
    ["input", "required" as const, "chip.mappingName", "settings.mapTo"],
    ["output", "output" as const, "chip.mappingFrom", "settings.mapFrom"],
  ])("names the %s mapping direction", (_, role, chipKey, labelKey) => {
    render(
      <StepEditorAttributesSection
        {...baseProps}
        attributes={[{ id: "a", role, name: "a", mappingName: "inner" }]}
      />
    );

    fireEvent.click(
      screen.getByRole("button", {
        name: t(`stepEditor.${chipKey}`, { name: "inner" }),
      })
    );
    expect(screen.getByDisplayValue("inner")).toHaveFocus();
    expect(
      document.querySelector('[data-field="mapping"] > span')
    ).toHaveTextContent(t(`stepEditor.${labelKey}`));
  });

  test.each([
    [90000, "1 minute 30 seconds"],
    [1500, "1 second 500 milliseconds"],
  ])("shows and focuses a deadline of %i ms", (deadline, duration) => {
    render(
      <StepEditorAttributesSection
        {...baseProps}
        attributes={[{ ...attributes[0], role: "optional", deadline }]}
      />
    );

    fireEvent.click(
      screen.getByRole("button", {
        name: t("stepEditor.chip.deadline", { duration }),
      })
    );
    const input = screen.getByTitle(t("durationInput.title"));
    expect(input).toHaveFocus();
    expect(input).toHaveValue(duration);
  });

  test("focuses the mapping script when no name is set", () => {
    const script = "value.total";
    render(
      <StepEditorAttributesSection
        {...baseProps}
        attributes={[{ ...attributes[0], mappingScript: script }]}
      />
    );

    fireEvent.click(
      screen.getByRole("button", {
        name: t("stepEditor.chip.mappingScript", { script }),
      })
    );
    expect(screen.getByDisplayValue(script)).toHaveFocus();
  });

  test("edits Const inline and Optional in settings with distinct labels", () => {
    render(
      <StepEditorAttributesSection
        {...baseProps}
        attributes={[
          { ...attributes[0], role: "const" },
          { ...attributes[1], role: "optional" },
        ]}
      />
    );
    const constant = screen.getByLabelText(t("liveStep.constValue"));
    expect(constant).toHaveAttribute("title", t("liveStep.constValue"));
    fireEvent.change(constant, { target: { value: "42" } });
    expect(baseProps.onUpdateAttribute).toHaveBeenCalledWith(
      "request",
      "defaultValue",
      "42"
    );

    openSettings("result");
    const fallback = screen.getByRole("textbox", {
      name: t("stepEditor.settings.default"),
    });
    expect(fallback).toHaveAttribute(
      "title",
      t("stepEditor.attributeDefaultTitle")
    );
    fireEvent.change(fallback, { target: { value: "false" } });
    expect(baseProps.onUpdateAttribute).toHaveBeenCalledWith(
      "result",
      "defaultValue",
      "false"
    );
  });

  test("labels the Optional settings and their controls", () => {
    render(
      <StepEditorAttributesSection
        {...baseProps}
        attributes={[{ ...attributes[0], role: "optional" }]}
      />
    );
    openSettings("request");
    for (const key of [
      "attribute.modifierDeadline",
      "attribute.modifierMatch",
      "attribute.modifierMapping",
      "stepEditor.settings.mapTo",
    ]) {
      expect(screen.getByRole("textbox", { name: t(key) })).toBeInTheDocument();
    }
    expect(
      screen.getByRole("group", { name: t("stepEditor.settings.default") })
    ).toContainElement(screen.getByLabelText(t("attribute.modifierDeadline")));
  });

  test("reserves implicit input names and prevents clearing into a collision", () => {
    render(
      <StepEditorAttributesSection
        {...baseProps}
        stepType="flow"
        flowInputOptions={[
          { name: "customer", required: true },
          { name: "count", required: false },
        ]}
        attributes={[
          { ...attributes[0], mappingName: "other" },
          { id: "customer", role: "required", name: "customer" },
          { id: "metric", role: "metric", name: "count", metricScript: "1" },
          {
            id: "alias",
            role: "optional",
            name: "alias",
            mappingName: "request",
          },
        ]}
      />
    );
    openSettings("request");
    fireEvent.click(
      screen.getByRole("button", {
        name: `${t("stepEditor.settings.mapTo")} other`,
      })
    );
    expect(screen.getByRole("option", { name: "customer" })).toBeDisabled();
    expect(screen.getByRole("option", { name: "count" })).toBeEnabled();
    expect(screen.getByRole("option", { name: "request" })).toBeDisabled();
  });

  test("reserves Flow mapping names separately for inputs and outputs", () => {
    render(
      <StepEditorAttributesSection
        {...baseProps}
        stepType="flow"
        flowInputOptions={[{ name: "shared", required: true }]}
        flowOutputOptions={["shared"]}
        attributes={[
          ...attributes,
          {
            id: "other",
            role: "optional",
            name: "other",
            mappingName: "shared",
          },
        ]}
      />
    );

    openSettings("request");
    fireEvent.click(
      screen.getByRole("button", {
        name: `${t("stepEditor.settings.mapTo")} request`,
      })
    );
    expect(screen.getByRole("option", { name: "shared" })).toBeDisabled();

    openSettings("result");
    fireEvent.click(
      screen.getByRole("button", {
        name: `${t("stepEditor.settings.mapFrom")} result`,
      })
    );
    expect(screen.getByRole("option", { name: "shared" })).toBeEnabled();
  });

  test("focuses a Flow mapping's name picker", () => {
    const name = "inner";
    render(
      <StepEditorAttributesSection
        {...baseProps}
        stepType="flow"
        flowInputOptions={[{ name, required: true }]}
        attributes={[{ ...attributes[0], mappingName: name }]}
      />
    );

    fireEvent.click(
      screen.getByRole("button", {
        name: t("stepEditor.chip.mappingName", { name }),
      })
    );
    expect(
      screen.getByRole("button", {
        name: `${t("stepEditor.settings.mapTo")} ${name}`,
      })
    ).toHaveFocus();
  });

  test("lets a Flow clear a mapping after its options disappear", () => {
    render(
      <StepEditorAttributesSection
        {...baseProps}
        stepType="flow"
        attributes={[{ ...attributes[0], mappingName: "old" }]}
      />
    );

    fireEvent.click(
      screen.getByRole("button", {
        name: t("stepEditor.chip.mappingName", { name: "old" }),
      })
    );
    const picker = screen.getByRole("button", {
      name: `${t("stepEditor.settings.mapTo")} old`,
    });
    expect(picker).toHaveFocus();
    fireEvent.click(picker);
    fireEvent.click(screen.getByRole("option", { name: "request" }));
    expect(baseProps.onUpdateAttribute).toHaveBeenCalledWith(
      "request",
      "mappingName",
      ""
    );
  });

  test("closes a panel when its last setting disappears", () => {
    const { rerender } = render(<StepEditorAttributesSection {...baseProps} />);
    openSettings("request");
    const row = screen.getByDisplayValue("request").closest(".attrRow");
    expect(row).toHaveClass("attrRowExpanded");

    rerender(
      <StepEditorAttributesSection
        {...baseProps}
        attributes={[{ ...attributes[0], role: "const" }]}
      />
    );
    expect(row).not.toHaveClass("attrRowExpanded");

    rerender(<StepEditorAttributesSection {...baseProps} />);
    expect(
      screen.getByRole("button", {
        name: `${t("stepEditor.attributeSettingsLabel")} request`,
      })
    ).toHaveAttribute("aria-expanded", "false");
  });

  test("expands one Attribute at a time", () => {
    render(<StepEditorAttributesSection {...baseProps} />);
    const settingsButton = (name: string) =>
      screen.getByRole("button", {
        name: `${t("stepEditor.attributeSettingsLabel")} ${name}`,
      });

    openSettings("request");
    expect(settingsButton("request")).toHaveAttribute("aria-expanded", "true");

    openSettings("result");
    expect(settingsButton("request")).toHaveAttribute("aria-expanded", "false");
    expect(settingsButton("result")).toHaveAttribute("aria-expanded", "true");

    openSettings("result");
    expect(settingsButton("result")).toHaveAttribute("aria-expanded", "false");
  });

  test("says when no Feeds are registered", () => {
    render(
      <StepEditorAttributesSection
        {...baseProps}
        attributes={[{ id: "total", role: "feed" as const, name: "total" }]}
      />
    );

    fireEvent.click(
      screen.getByRole("button", { name: t("stepEditor.feedSelect") })
    );
    expect(
      screen.getByRole("option", { name: t("stepEditor.feedNoneRegistered") })
    ).toBeInTheDocument();
  });

  test("edits a feed attribute's match", () => {
    render(
      <StepEditorAttributesSection
        {...baseProps}
        attributes={[
          {
            id: "total",
            role: "feed" as const,
            name: "total",
            feedId: "order-total",
            matchScript: "value < 5",
          },
        ]}
      />
    );

    fireEvent.click(
      screen.getByRole("button", {
        name: t("stepEditor.chip.match", { script: "value < 5" }),
      })
    );
    fireEvent.change(screen.getByDisplayValue("value < 5"), {
      target: { value: "value < 10" },
    });
    expect(baseProps.onUpdateAttribute).toHaveBeenCalledWith(
      "total",
      "matchScript",
      "value < 10"
    );
  });

  test("picks the Feed a feed attribute reads", () => {
    const feed = {
      seed: "0",
      fold: { language: "argyll", source: "feed" },
      attributes: ["amount"],
    };
    useFlowStore.setState({
      feeds: [
        { ...feed, id: "order-total", name: "Order Total" },
        { ...feed, id: "grand-total", name: "Grand Total" },
      ],
    });
    render(
      <StepEditorAttributesSection
        {...baseProps}
        attributes={[
          {
            id: "total",
            role: "feed" as const,
            name: "total",
            feedId: "order-total",
          },
        ]}
      />
    );

    const picker = screen.getByRole("button", {
      name: t("stepEditor.feedSelect"),
    });
    expect(picker).toHaveTextContent("Order Total (order-total)");
    fireEvent.click(picker);
    fireEvent.click(
      screen.getByRole("option", { name: "Grand Total (grand-total)" })
    );
    expect(baseProps.onUpdateAttribute).toHaveBeenCalledWith(
      "total",
      "feedId",
      "grand-total"
    );
    openSettings("total");
    expect(document.querySelector('[data-field="mapping"]')).toBeNull();
  });

  test("picks a metadata key by label", () => {
    render(
      <StepEditorAttributesSection
        {...baseProps}
        attributes={[
          {
            id: "callback",
            role: "meta" as const,
            name: "callback",
            metaKey: "webhook_url",
          },
        ]}
      />
    );

    const picker = screen.getByRole("button", {
      name: t("stepEditor.metaKeySelect"),
    });
    expect(picker).toHaveTextContent(
      `${t("stepEditor.metaKey.webhook_url")} (webhook_url)`
    );
    expect(screen.getAllByRole("textbox")).toHaveLength(1);

    fireEvent.click(picker);
    fireEvent.click(
      screen.getByRole("option", {
        name: `${t("stepEditor.metaKey.parent_flow_id")} (parent_flow_id)`,
      })
    );
    expect(baseProps.onUpdateAttribute).toHaveBeenCalledWith(
      "callback",
      "metaKey",
      "parent_flow_id"
    );
  });

  test("shows a metric preset by label and selector", () => {
    render(
      <StepEditorAttributesSection
        {...baseProps}
        attributes={[
          {
            id: "took",
            role: "metric" as const,
            name: "took",
            metricScript: "elapsed",
          },
        ]}
      />
    );

    const picker = screen.getByRole("button", {
      name: t("stepEditor.metricPresetSelect"),
    });
    expect(picker).toHaveTextContent(
      `${t("stepEditor.metricSelector.elapsed")} (elapsed)`
    );
    expect(screen.getAllByRole("textbox")).toHaveLength(1);

    fireEvent.click(picker);
    fireEvent.click(
      screen.getByRole("option", {
        name: `${t("stepEditor.metricSelector.work.failed")} (work.failed)`,
      })
    );
    expect(baseProps.onUpdateAttribute).toHaveBeenCalledWith(
      "took",
      "metricScript",
      "work.failed"
    );
  });

  test("edits a custom metric selector", () => {
    render(
      <StepEditorAttributesSection
        {...baseProps}
        attributes={[
          {
            id: "took",
            role: "metric" as const,
            name: "took",
            metricScript: "elapsed",
          },
        ]}
      />
    );

    fireEvent.click(
      screen.getByRole("button", { name: t("stepEditor.metricPresetSelect") })
    );
    fireEvent.click(
      screen.getByRole("option", {
        name: t("stepEditor.metricSelector.custom"),
      })
    );
    const input = screen.getByPlaceholderText(
      t("stepEditor.metricSelectorPlaceholder")
    );
    expect(input).toHaveValue("elapsed");
    fireEvent.change(input, { target: { value: "work.attempts.max * 2" } });
    expect(baseProps.onUpdateAttribute).toHaveBeenCalledWith(
      "took",
      "metricScript",
      "work.attempts.max * 2"
    );
  });

  test("opens a non-preset metric selector as custom", () => {
    render(
      <StepEditorAttributesSection
        {...baseProps}
        attributes={[
          {
            id: "tries",
            role: "metric" as const,
            name: "tries",
            metricScript: "work.attempts.max * 2",
          },
        ]}
      />
    );

    expect(
      screen.getByPlaceholderText(t("stepEditor.metricSelectorPlaceholder"))
    ).toHaveValue("work.attempts.max * 2");
  });

  test("ignores a hidden mapping when checking compensation", () => {
    render(
      <StepEditorAttributesSection
        {...baseProps}
        handling="compensated"
        attributes={[
          { ...attributes[0], role: "const", mappingName: "result" },
          { ...attributes[1], compensated: true },
        ]}
      />
    );
    openSettings("request");
    expect(compensation("request", true)).toBeEnabled();
  });

  test("blocks a duplicate selected inner name", () => {
    render(
      <StepEditorAttributesSection
        {...baseProps}
        handling="compensated"
        attributes={[
          { ...attributes[0], mappingName: "value", compensated: true },
          { ...attributes[1], mappingName: "value" },
        ]}
      />
    );
    openSettings("result");

    expect(compensation("result", true)).toBeDisabled();
    expect(compensation("result", false)).toBeDisabled();
  });

  test.each([
    ["required" as const, undefined, "stepEditor.scriptValue.first"],
    ["required" as const, "last" as const, "stepEditor.scriptValue.last"],
    ["required" as const, "all" as const, "stepEditor.scriptValue.collected"],
    ["optional" as const, "any" as const, "stepEditor.scriptValue.collected"],
    ["output" as const, undefined, "stepEditor.scriptValue.output"],
  ])(
    "tells a %s %s mapping script what value holds",
    (role, collect, hintKey) => {
      render(
        <StepEditorAttributesSection
          {...baseProps}
          attributes={[{ id: "a", role, name: "a", collect }]}
        />
      );
      openSettings("a");

      expect(screen.getByPlaceholderText(t(hintKey))).toBeInTheDocument();
    }
  );

  test.each([
    ["first", "firstOrDefault"],
    ["last", "lastOrDefault"],
    ["all", "arrayOrDefault"],
    ["some", "arrayOrDefault"],
    ["any", "arrayOrDefault"],
  ] as const)("explains the optional %s fallback", (collect, hint) => {
    render(
      <StepEditorAttributesSection
        {...baseProps}
        attributes={[
          { ...attributes[0], role: "optional", collect, defaultValue: "42" },
        ]}
      />
    );
    openSettings("request");
    expect(
      screen.getByPlaceholderText(t(`stepEditor.scriptValue.${hint}`))
    ).toBeInTheDocument();
  });

  test("states whether a compensated Attribute is passed", () => {
    render(
      <StepEditorAttributesSection
        {...baseProps}
        handling="compensated"
        attributes={[
          {
            id: "on",
            role: "required" as const,
            name: "on",
            compensated: true,
          },
          { id: "off", role: "required" as const, name: "off" },
        ]}
      />
    );

    openSettings("on");
    expect(compensation("on", true)).toHaveAttribute("aria-pressed", "true");
    expect(compensation("on", false)).toHaveAttribute("aria-pressed", "false");
    openSettings("off");
    expect(compensation("off", false)).toHaveAttribute("aria-pressed", "true");
    fireEvent.click(compensation("off", true));
    expect(baseProps.onUpdateAttribute).toHaveBeenCalledWith(
      "off",
      "compensated",
      true
    );
  });

  test("lets a compensated chip clear a flag its handling forbids", () => {
    const { rerender } = render(
      <StepEditorAttributesSection
        {...baseProps}
        attributes={[
          {
            id: "color",
            role: "const" as const,
            name: "color",
            compensated: true,
          },
        ]}
      />
    );

    fireEvent.click(
      screen.getByRole("button", { name: t("stepEditor.chip.compensated") })
    );
    expect(compensation("color", true)).toHaveFocus();
    fireEvent.click(compensation("color", false));
    rerender(
      <StepEditorAttributesSection
        {...baseProps}
        attributes={[{ id: "color", role: "const", name: "color" }]}
      />
    );
    expect(screen.getByDisplayValue("color")).toHaveFocus();
    expect(baseProps.onUpdateAttribute).toHaveBeenCalledWith(
      "color",
      "compensated",
      false
    );
  });

  test("shows a schema info icon for typed attribute names", () => {
    useFlowStore.setState({
      schemas: [{ name: "request", schema: { type: "object" } }],
    });

    render(<StepEditorAttributesSection {...baseProps} />);

    expect(
      screen.getAllByRole("img", { name: t("schemaManager.schemaLabel") })
    ).toHaveLength(1);
    fireEvent.mouseOver(
      screen.getByRole("img", { name: t("schemaManager.schemaLabel") })
    );
    expect(screen.getByText(/"type": "object"/)).toBeInTheDocument();
  });

  test("keeps the match icon when filled", () => {
    const { rerender } = render(<StepEditorAttributesSection {...baseProps} />);
    openSettings("request");
    const matchInput = () =>
      screen.getByTitle(t("stepEditor.attributeMatchTitle"));
    expect(
      matchInput().parentElement?.querySelector(".lucide-filter")
    ).toBeInTheDocument();

    rerender(
      <StepEditorAttributesSection
        {...baseProps}
        attributes={[{ ...attributes[0], matchScript: "value > 1" }]}
      />
    );
    expect(
      matchInput().parentElement?.querySelector(".lucide-filter")
    ).toBeInTheDocument();
  });

  test("shows chip icons in default and mapping fields", () => {
    render(
      <StepEditorAttributesSection
        {...baseProps}
        attributes={[{ ...attributes[0], role: "optional" }]}
      />
    );
    openSettings("request");
    const fieldOf = (name: string) =>
      screen.getByRole("textbox", { name }).parentElement;

    expect(
      fieldOf(t("stepEditor.settings.default"))?.querySelector(
        ".lucide-circle-dot"
      )
    ).toBeInTheDocument();
    expect(
      fieldOf(t("stepEditor.settings.mapTo"))?.querySelector(
        ".lucide-arrow-right-left"
      )
    ).toBeInTheDocument();
  });
});
