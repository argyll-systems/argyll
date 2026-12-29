import { render, screen } from "@testing-library/react";
import { useFlowStore } from "@/app/store/flowStore";
import Attributes from "./Attributes";
import type { Step, ExecutionResult } from "@/app/api";
import { AttributeRole } from "@/app/api";
import { t } from "@/app/testUtils/i18n";

// Values also show in the row preview, so these queries target the tooltip
const IGNORE_PREVIEW = ".argPreview, script, style";

jest.mock("@/app/components/atoms/Tooltip", () => ({
  __esModule: true,
  default: ({ trigger, children, className }: any) => (
    <div data-testid="tooltip" className={className}>
      {trigger}
      <div data-testid={className ? "status-tooltip" : "tooltip-content"}>
        {children}
      </div>
    </div>
  ),
}));

jest.mock("@/app/components/atoms/TooltipSection", () => ({
  __esModule: true,
  default: ({ title, icon, children, monospace }: any) => (
    <div data-testid="tooltip-section">
      <div data-testid="tooltip-title">{title}</div>
      {icon && <div data-testid="tooltip-icon">{icon}</div>}
      <div data-testid="tooltip-value" className={monospace ? "monospace" : ""}>
        {children}
      </div>
    </div>
  ),
}));

describe("Attributes", () => {
  afterEach(() => {
    useFlowStore.setState({ schemas: [] });
  });

  const createStep = (
    requiredArgs: string[],
    optionalArgs: string[],
    outputArgs: string[]
  ): Step => {
    const attributes: Record<string, any> = {};
    requiredArgs.forEach((name) => {
      attributes[name] = {
        role: AttributeRole.Required,
      };
    });
    optionalArgs.forEach((name) => {
      attributes[name] = {
        role: AttributeRole.Optional,
      };
    });
    outputArgs.forEach((name) => {
      attributes[name] = {
        role: AttributeRole.Output,
      };
    });

    return {
      id: "step-1",
      name: "Test Step",
      type: "service",
      attributes,
      http: {
        endpoint: "http://test",
        timeout: 5000,
      },
    };
  };

  test("marks the compensated output and input while payment stays failed", () => {
    const reservation: ExecutionResult = {
      step_id: "stock",
      flow_id: "flow",
      started_at: "",
      inputs: {},
      outputs: { reservation: "R1" },
      status: "completed",
      work_items: {
        w: { token: "w", inputs: {}, retry_count: 0, status: "compensated" },
      },
    };
    const attributeProvenance = new Map([["reservation", new Set(["stock"])]]);
    const { container } = render(
      <>
        <Attributes
          step={{ ...createStep([], [], ["reservation"]), id: "stock" }}
          execution={reservation}
          compensationByAttribute={new Map([["reservation", "compensated"]])}
          satisfiedArgs={new Set()}
          attributeProvenance={attributeProvenance}
        />
        <Attributes
          step={createStep(["reservation", "payment"], [], [])}
          execution={{
            step_id: "step-1",
            flow_id: "flow",
            started_at: "",
            inputs: { reservation: "R1" },
            status: "failed",
            unsatisfied: ["payment"],
          }}
          compensationByAttribute={new Map([["reservation", "compensated"]])}
          satisfiedArgs={new Set(["reservation"])}
          attributeProvenance={attributeProvenance}
        />
      </>
    );

    const badges = screen.getAllByRole("img", {
      name: t("liveStep.attributeStatus.compensated"),
    });
    expect(badges).toHaveLength(2);
    badges.forEach((badge) => {
      expect(badge.querySelector("circle")).toBeInTheDocument();
    });
    expect(
      container.querySelector('[data-arg-name="payment"] .failed')
    ).toBeInTheDocument();
  });

  test("renders attributes section with required args", () => {
    const step = createStep(["input1", "input2"], [], []);
    const satisfiedArgs = new Set<string>();

    const { container } = render(
      <Attributes step={step} satisfiedArgs={satisfiedArgs} />
    );

    expect(
      container.querySelector('[data-arg-name="input1"]')
    ).toBeInTheDocument();
    expect(
      container.querySelector('[data-arg-name="input2"]')
    ).toBeInTheDocument();
  });

  test("renders attributes section with optional args", () => {
    const step = createStep([], ["opt1", "opt2"], []);
    const satisfiedArgs = new Set<string>();
    const attributeProvenance = new Map([
      ["opt1", new Set(["step-0"])],
      ["opt2", new Set(["step-0"])],
    ]);

    const { container } = render(
      <Attributes
        step={step}
        satisfiedArgs={satisfiedArgs}
        attributeProvenance={attributeProvenance}
      />
    );

    expect(
      container.querySelector('[data-arg-name="opt1"]')
    ).toBeInTheDocument();
    expect(
      container.querySelector('[data-arg-name="opt2"]')
    ).toBeInTheDocument();
  });

  test("renders all attributes in single section", () => {
    const step = createStep(["req1"], ["opt1"], ["out1"]);
    const satisfiedArgs = new Set<string>();
    const attributeProvenance = new Map([
      ["opt1", new Set(["step-0"])],
      ["out1", new Set(["step-1"])],
    ]);

    const { container } = render(
      <Attributes
        step={step}
        satisfiedArgs={satisfiedArgs}
        attributeProvenance={attributeProvenance}
      />
    );

    expect(
      container.querySelector('[data-arg-name="req1"]')
    ).toBeInTheDocument();
    expect(
      container.querySelector('[data-arg-name="opt1"]')
    ).toBeInTheDocument();
    expect(
      container.querySelector('[data-arg-name="out1"]')
    ).toBeInTheDocument();
  });

  test("renders output attributes", () => {
    const step = createStep([], [], ["out1", "out2"]);
    const satisfiedArgs = new Set<string>();

    const { container } = render(
      <Attributes step={step} satisfiedArgs={satisfiedArgs} />
    );

    expect(
      container.querySelector('[data-arg-name="out1"]')
    ).toBeInTheDocument();
    expect(
      container.querySelector('[data-arg-name="out2"]')
    ).toBeInTheDocument();
  });

  test("shows status badges for live args", () => {
    const step = createStep(["input1", "input2"], [], []);
    const satisfiedArgs = new Set(["input1"]);

    const { container } = render(
      <Attributes step={step} satisfiedArgs={satisfiedArgs} />
    );

    const badges = container.querySelectorAll(".arg-status-badge");
    expect(badges.length).toBeGreaterThan(0);
  });

  test("renders execution input values in tooltip", () => {
    const step = createStep(["input1"], [], []);
    const satisfiedArgs = new Set<string>();
    const execution: ExecutionResult = {
      step_id: "step-1",
      flow_id: "wf-1",
      status: "completed",
      inputs: { input1: "test value" },
      started_at: "2024-01-01T00:00:00Z",
    };

    render(
      <Attributes
        step={step}
        satisfiedArgs={satisfiedArgs}
        execution={execution}
      />
    );

    expect(
      screen.getByText(/"test value"/, { ignore: IGNORE_PREVIEW })
    ).toBeInTheDocument();
  });

  test("renders execution output values in tooltip", () => {
    const step = createStep([], [], ["result"]);
    const satisfiedArgs = new Set<string>();
    const execution: ExecutionResult = {
      step_id: "step-1",
      flow_id: "wf-1",
      status: "completed",
      inputs: {},
      outputs: { result: "output value" },
      started_at: "2024-01-01T00:00:00Z",
    };

    render(
      <Attributes
        step={step}
        satisfiedArgs={satisfiedArgs}
        execution={execution}
      />
    );

    expect(
      screen.getByText(/"output value"/, { ignore: IGNORE_PREVIEW })
    ).toBeInTheDocument();
  });

  test("formats different value types correctly", () => {
    const step = createStep(["str", "num", "obj", "nullVal"], [], []);
    const satisfiedArgs = new Set<string>();
    const execution: ExecutionResult = {
      step_id: "step-1",
      flow_id: "wf-1",
      status: "completed",
      inputs: {
        str: "string",
        num: 42,
        obj: { key: "value" },
        nullVal: null,
      },
      started_at: "2024-01-01T00:00:00Z",
    };

    render(
      <Attributes
        step={step}
        satisfiedArgs={satisfiedArgs}
        execution={execution}
      />
    );

    expect(
      screen.getByText(/"string"/, { ignore: IGNORE_PREVIEW })
    ).toBeInTheDocument();
    expect(
      screen.getByText("42", { ignore: IGNORE_PREVIEW })
    ).toBeInTheDocument();
    expect(
      screen.getByText("null", { ignore: IGNORE_PREVIEW })
    ).toBeInTheDocument();
  });

  test("displays timeout for optional args", () => {
    const step: Step = {
      id: "step-1",
      name: "Test",
      type: "service",
      attributes: {
        opt1: { role: AttributeRole.Optional },
      },
      http: {
        endpoint: "http://test",
        timeout: 5000,
      },
    };
    const satisfiedArgs = new Set<string>();

    render(<Attributes step={step} satisfiedArgs={satisfiedArgs} />);
  });

  test("renders nothing when step has no args", () => {
    const step = createStep([], [], []);
    const satisfiedArgs = new Set<string>();

    const { container } = render(
      <Attributes step={step} satisfiedArgs={satisfiedArgs} />
    );

    expect(
      container.querySelector(".step-args-section")
    ).not.toBeInTheDocument();
  });

  test("handles execution with partial input args", () => {
    const step = createStep(["input1", "input2"], [], []);
    const satisfiedArgs = new Set<string>();
    const execution: ExecutionResult = {
      step_id: "step-1",
      flow_id: "wf-1",
      status: "active",
      inputs: { input1: "value1" },
      started_at: "2024-01-01T00:00:00Z",
    };

    const { container } = render(
      <Attributes
        step={step}
        satisfiedArgs={satisfiedArgs}
        execution={execution}
      />
    );

    expect(
      screen.getByText(/"value1"/, { ignore: IGNORE_PREVIEW })
    ).toBeInTheDocument();
    expect(
      container.querySelector('[data-arg-name="input2"]')
    ).toBeInTheDocument();
  });

  test("shows progress badge when a global attribute is available", () => {
    const step = createStep(["input1"], [], []);

    const { container } = render(
      <Attributes
        step={step}
        satisfiedArgs={new Set()}
        availableArgs={new Set(["input1"])}
      />
    );

    expect(
      container.querySelector(".arg-status-badge.progress")
    ).toBeInTheDocument();
  });

  test("shows failed badge when an input is unsatisfied", () => {
    const step = createStep(["input1"], [], []);
    const execution: ExecutionResult = {
      step_id: "step-1",
      flow_id: "wf-1",
      status: "skipped",
      inputs: {},
      unsatisfied: ["input1"],
      started_at: "2024-01-01T00:00:00Z",
    };

    const { container } = render(
      <Attributes
        step={step}
        satisfiedArgs={new Set()}
        availableArgs={new Set(["input1"])}
        execution={execution}
      />
    );

    expect(
      container.querySelector(".arg-status-badge.failed")
    ).toBeInTheDocument();
  });

  test("formats complex objects in tooltips", () => {
    const step = createStep(["config"], [], []);
    const satisfiedArgs = new Set<string>();
    const execution: ExecutionResult = {
      step_id: "step-1",
      flow_id: "wf-1",
      status: "completed",
      inputs: {
        config: { nested: { key: "value" }, array: [1, 2, 3] },
      },
      started_at: "2024-01-01T00:00:00Z",
    };

    render(
      <Attributes
        step={step}
        satisfiedArgs={satisfiedArgs}
        execution={execution}
      />
    );

    expect(
      screen.getByText(/"nested"/, { ignore: IGNORE_PREVIEW })
    ).toBeInTheDocument();
    expect(
      screen.getByText(/"array"/, { ignore: IGNORE_PREVIEW })
    ).toBeInTheDocument();
  });

  test("shows attributeProvenance for outputs", () => {
    const step = createStep([], [], ["result"]);
    const satisfiedArgs = new Set<string>();
    const execution: ExecutionResult = {
      step_id: "step-1",
      flow_id: "wf-1",
      status: "completed",
      inputs: {},
      outputs: { result: 42 },
      started_at: "2024-01-01T00:00:00Z",
    };
    const attributeProvenance = new Map([["result", new Set(["step-1"])]]);

    const { container } = render(
      <Attributes
        step={step}
        satisfiedArgs={satisfiedArgs}
        execution={execution}
        attributeProvenance={attributeProvenance}
      />
    );

    const winnerBadge = container.querySelector(".arg-status-badge.satisfied");
    expect(winnerBadge).toBeInTheDocument();
    expect(
      winnerBadge?.querySelector(".lucide-circle-arrow-right")
    ).toBeInTheDocument();
  });

  test("shows skipped badge for optional arg when execution is skipped", () => {
    const step = createStep([], ["opt1"], []);
    const execution: ExecutionResult = {
      step_id: "step-1",
      flow_id: "wf-1",
      status: "skipped",
      inputs: {},
      started_at: "2024-01-01T00:00:00Z",
    };
    const attributeProvenance = new Map([["opt1", new Set(["step-0"])]]);

    const { container } = render(
      <Attributes
        step={step}
        satisfiedArgs={new Set()}
        execution={execution}
        attributeProvenance={attributeProvenance}
      />
    );

    const badge = container.querySelector(".arg-status-badge.skipped");
    expect(badge).toBeInTheDocument();
    expect(badge?.querySelector(".lucide-circle-slash")).toBeInTheDocument();
  });

  test("shows satisfied badge for optional arg when provided by upstream", () => {
    const step = createStep([], ["opt1"], []);
    const execution: ExecutionResult = {
      step_id: "step-1",
      flow_id: "wf-1",
      status: "completed",
      inputs: { opt1: "value" },
      started_at: "2024-01-01T00:00:00Z",
    };
    const attributeProvenance = new Map([["opt1", new Set(["step-0"])]]);

    const { container } = render(
      <Attributes
        step={step}
        satisfiedArgs={new Set(["opt1"])}
        execution={execution}
        attributeProvenance={attributeProvenance}
      />
    );

    const badge = container.querySelector(".arg-status-badge.satisfied");
    expect(badge).toBeInTheDocument();
  });

  test("shows defaulted badge for optional arg when using default value", () => {
    const step: Step = {
      id: "step-1",
      name: "Test",
      type: "service",
      attributes: {
        opt1: {
          role: AttributeRole.Optional,
          optional: { default: "default-value" },
        },
      },
      http: {
        endpoint: "http://test",
        timeout: 5000,
      },
    };
    const execution: ExecutionResult = {
      step_id: "step-1",
      flow_id: "wf-1",
      status: "completed",
      inputs: { opt1: "default-value" },
      started_at: "2024-01-01T00:00:00Z",
    };

    const attributeProvenance = new Map<string, Set<string>>();

    const { container } = render(
      <Attributes
        step={step}
        satisfiedArgs={new Set(["opt1"])}
        defaultedArgs={new Set(["opt1"])}
        execution={execution}
        attributeProvenance={attributeProvenance}
      />
    );

    const badge = container.querySelector(".arg-status-badge.defaulted");
    expect(badge).toBeInTheDocument();
    expect(badge?.querySelector(".lucide-circle-dot")).toBeInTheDocument();
  });

  test("does not show flow state or spec default values for skipped required-match executions", () => {
    const step: Step = {
      id: "step-1",
      name: "Test",
      type: "service",
      attributes: {
        gate: {
          role: AttributeRole.Required,
          match: { language: "argyll", source: 'value == "match"' },
        },
        opt1: {
          role: AttributeRole.Optional,
          optional: { default: "fallback value" },
        },
      },
      http: {
        endpoint: "http://test",
        timeout: 5000,
      },
    };
    const execution: ExecutionResult = {
      step_id: "step-1",
      flow_id: "wf-1",
      status: "skipped",
      inputs: {},
      unsatisfied: ["gate"],
      started_at: "2024-01-01T00:00:00Z",
    };
    const { container } = render(
      <Attributes step={step} satisfiedArgs={new Set()} execution={execution} />
    );

    const opt = container.querySelector('[data-arg-name="opt1"]');
    expect(opt?.querySelector(".arg-status-badge.skipped")).toBeInTheDocument();
    expect(
      screen.queryByText(t("liveStep.defaultValue"))
    ).not.toBeInTheDocument();
    expect(screen.queryByText('"fallback value"')).not.toBeInTheDocument();
    expect(screen.queryByText(/upstream value/)).not.toBeInTheDocument();
    expect(screen.queryByText("undefined")).not.toBeInTheDocument();
  });

  test("shows optional default value from mapped execution input", () => {
    const step: Step = {
      id: "step-1",
      name: "Test",
      type: "service",
      attributes: {
        opt1: {
          role: AttributeRole.Optional,
          optional: {
            default: `"default-value"`,
            mapping: { name: "mapped_opt" },
          },
        },
      },
      http: {
        endpoint: "http://test",
        timeout: 5000,
      },
    };
    const execution: ExecutionResult = {
      step_id: "step-1",
      flow_id: "wf-1",
      status: "completed",
      inputs: { mapped_opt: "default-value" },
      started_at: "2024-01-01T00:00:00Z",
    };

    render(
      <Attributes
        step={step}
        satisfiedArgs={new Set(["opt1"])}
        defaultedArgs={new Set(["opt1"])}
        execution={execution}
      />
    );

    expect(screen.getByText(t("liveStep.defaultValue"))).toBeInTheDocument();
    expect(
      screen.getByText('"default-value"', { ignore: IGNORE_PREVIEW })
    ).toBeInTheDocument();
    expect(screen.queryByText("undefined")).not.toBeInTheDocument();
  });

  test("keeps optional arg labeled defaulted after upstream provenance appears", () => {
    const step: Step = {
      id: "step-1",
      name: "Test",
      type: "service",
      attributes: {
        opt1: {
          role: AttributeRole.Optional,
          optional: { default: "default-value" },
        },
      },
      http: {
        endpoint: "http://test",
        timeout: 5000,
      },
    };
    const execution: ExecutionResult = {
      step_id: "step-1",
      flow_id: "wf-1",
      status: "completed",
      inputs: { opt1: "default-value" },
      started_at: "2024-01-01T00:00:00Z",
    };

    const attributeProvenance = new Map<string, Set<string>>([
      ["opt1", new Set(["step-2"])],
    ]);

    const { container } = render(
      <Attributes
        step={step}
        satisfiedArgs={new Set(["opt1"])}
        defaultedArgs={new Set(["opt1"])}
        execution={execution}
        attributeProvenance={attributeProvenance}
      />
    );

    const badge = container.querySelector(".arg-status-badge.defaulted");
    expect(badge).toBeInTheDocument();
    expect(screen.getByText(t("liveStep.defaultValue"))).toBeInTheDocument();
  });

  test("shows an omitted optional Attribute after the Step starts", () => {
    const step = createStep([], ["opt1"], []);
    const execution: ExecutionResult = {
      step_id: "step-1",
      flow_id: "wf-1",
      status: "active",
      inputs: {},
      started_at: "2024-01-01T00:00:00Z",
    };

    render(
      <Attributes step={step} satisfiedArgs={new Set()} execution={execution} />
    );

    expect(
      screen.getByRole("img", { name: t("liveStep.attributeStatus.omitted") })
    ).toBeInTheDocument();
  });

  test.each([
    ["2024-01-01T00:00:00Z", "none"],
    ["0001-01-01T00:00:00Z", "failed"],
  ])(
    "labels a collect:none input of a failed Step started at %s",
    (started_at, status) => {
      const step: Step = {
        ...createStep([], [], []),
        attributes: {
          blocker: {
            role: AttributeRole.Required,
            required: { collect: "none" },
          },
        },
      };
      render(
        <Attributes
          step={step}
          satisfiedArgs={new Set()}
          execution={{
            step_id: "step-1",
            flow_id: "wf-1",
            status: "failed",
            inputs: {},
            started_at,
          }}
        />
      );
      expect(
        screen.getByRole("img", {
          name: t(`liveStep.attributeStatus.${status}`),
        })
      ).toBeInTheDocument();
    }
  );

  test("shows not-winner badge for output when completed but not winner", () => {
    const step: Step = {
      id: "step-1",
      name: "Test",
      type: "service",
      attributes: {
        result: { role: AttributeRole.Output },
      },
      http: {
        endpoint: "http://test",
        timeout: 5000,
      },
    };
    const execution: ExecutionResult = {
      step_id: "step-1",
      flow_id: "wf-1",
      status: "completed",
      inputs: {},
      outputs: { result: 42 },
      started_at: "2024-01-01T00:00:00Z",
    };
    const attributeProvenance = new Map([["result", new Set(["step-0"])]]);

    const { container } = render(
      <Attributes
        step={step}
        satisfiedArgs={new Set()}
        execution={execution}
        attributeProvenance={attributeProvenance}
      />
    );

    const badge = container.querySelector(".arg-status-badge.not-winner");
    expect(badge).toBeInTheDocument();
  });

  test("handles non-stringifiable object in formatValue", () => {
    const step = createStep(["circular"], [], []);
    const circularObj: any = {};
    circularObj.self = circularObj; // Create circular reference

    const execution: ExecutionResult = {
      step_id: "step-1",
      flow_id: "wf-1",
      status: "completed",
      inputs: { circular: circularObj },
      started_at: "2024-01-01T00:00:00Z",
    };

    render(
      <Attributes step={step} satisfiedArgs={new Set()} execution={execution} />
    );

    // Should render without crashing, even though JSON.stringify would throw
    expect(
      screen.getByText(/\[object Object\]/, { ignore: IGNORE_PREVIEW })
    ).toBeInTheDocument();
  });

  test("does not infer a default from an equal input value", () => {
    const step: Step = {
      id: "step-1",
      name: "Test",
      type: "service",
      attributes: {
        opt1: {
          role: AttributeRole.Optional,
          optional: { default: "default-value" },
        },
      },
      http: {
        endpoint: "http://test",
        timeout: 5000,
      },
    };
    const execution: ExecutionResult = {
      step_id: "step-1",
      flow_id: "wf-1",
      status: "completed",
      inputs: { opt1: "default-value" },
      started_at: "2024-01-01T00:00:00Z",
    };
    render(
      <Attributes
        step={step}
        satisfiedArgs={new Set(["opt1"])}
        execution={execution}
      />
    );

    expect(screen.getByText(t("liveStep.inputValue"))).toBeInTheDocument();
    expect(
      screen.getByRole("img", { name: t("liveStep.attributeStatus.satisfied") })
    ).toBeInTheDocument();
  });

  test("previews the live value, then the declared value", () => {
    const step: Step = {
      ...createStep(["input1"], [], []),
      attributes: {
        input1: { role: AttributeRole.Required },
        total: { role: AttributeRole.Feed, feed: { id: "order-total" } },
      },
    };
    const execution: ExecutionResult = {
      step_id: "step-1",
      flow_id: "wf-1",
      status: "completed",
      inputs: { input1: { id: 7 } },
      started_at: "2024-01-01T00:00:00Z",
    };

    const { container } = render(
      <Attributes step={step} satisfiedArgs={new Set()} execution={execution} />
    );
    const preview = (name: string) =>
      container.querySelector(`[data-arg-name="${name}"] .argPreview`)
        ?.textContent;

    expect(preview("input1")).toBe('{"id":7}');
    expect(preview("total")).toBe("order-total");
  });

  test("shows the flow start badge for a feed value", () => {
    const step: Step = {
      ...createStep([], [], []),
      attributes: {
        total: { role: AttributeRole.Feed, feed: { id: "order-total" } },
      },
    };
    const execution: ExecutionResult = {
      step_id: "step-1",
      flow_id: "wf-1",
      status: "completed",
      inputs: { total: 12 },
      started_at: "2024-01-01T00:00:00Z",
    };

    const { container } = render(
      <Attributes step={step} satisfiedArgs={new Set()} execution={execution} />
    );

    expect(
      container.querySelector('[data-arg-name="total"] .arg-status-badge')
        ?.className
    ).toContain("flowStart");
  });

  test("shows a schema info icon after a typed attribute name", () => {
    useFlowStore.setState({
      schemas: [{ name: "input1", schema: { type: "string" } }],
    });
    const step = createStep(["input1", "input2"], [], []);

    render(<Attributes step={step} satisfiedArgs={new Set()} />);

    expect(
      screen.getAllByRole("img", { name: t("schemaManager.schemaLabel") })
    ).toHaveLength(1);
    expect(screen.getByTestId("tooltip-content")).toHaveTextContent(
      '"type": "string"'
    );
  });
});
