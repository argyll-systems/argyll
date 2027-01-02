import { t } from "@/app/testUtils/i18n";
import { fireEvent, render, renderHook, screen } from "@testing-library/react";
import { useAttributeStatusBadge } from "./useAttributeDisplay";

describe("useAttributeStatusBadge", () => {
  it.each(["notWinner", "compensated"])("explains %s on hover", (status) => {
    const { result } = renderHook(() => useAttributeStatusBadge());
    render(
      result.current("output", {
        executionStatus: "completed",
        isSatisfied: false,
        isWinner: status === "compensated",
        compensation: status === "compensated" ? "compensated" : undefined,
      })
    );
    const label = t(`liveStep.attributeStatus.${status}`);
    const icon = screen.getByRole("img", { name: label });
    expect(screen.queryByText(label)).not.toBeInTheDocument();
    fireEvent.mouseOver(icon);
    const tooltip = screen.getByText(label).closest(".portal");
    expect(
      screen
        .getByText(`${t("liveStep.attributeStatusTitle")}:`)
        .closest(".portal")
    ).toBe(tooltip);
    expect(tooltip).toBeInTheDocument();
    fireEvent.mouseLeave(icon);
    expect(tooltip).not.toBeInTheDocument();
  });

  it("returns a function", () => {
    const { result } = renderHook(() => useAttributeStatusBadge());
    expect(typeof result.current).toBe("function");
  });

  it("renders required satisfied status", () => {
    const { result } = renderHook(() => useAttributeStatusBadge());
    const badge = result.current("required", {
      isSatisfied: true,
      executionStatus: "active",
    });

    expect(badge).not.toBeNull();
    expect(badge?.props.className).toContain("satisfied");
  });

  it.each(["required", "optional"] as const)(
    "renders a settled %s input as ready before the Step starts",
    (role) => {
      const { result } = renderHook(() => useAttributeStatusBadge());
      const badge = result.current(role, {
        isSatisfied: true,
        executionStatus: "pending",
      });

      expect(badge?.props.className).toContain("satisfied");
      expect(badge?.props.status).toBe("ready");
    }
  );

  it("renders required pending status", () => {
    const { result } = renderHook(() => useAttributeStatusBadge());
    const badge = result.current("required", { isSatisfied: false });

    expect(badge).not.toBeNull();
    expect(badge?.props.className).toContain("pending");
  });

  it("renders required progress status when a candidate value is available", () => {
    const { result } = renderHook(() => useAttributeStatusBadge());
    const badge = result.current("required", {
      isSatisfied: false,
      isAvailable: true,
    });

    expect(badge).not.toBeNull();
    expect(badge?.props.className).toContain("progress");
  });

  it("renders required failed status when unsatisfied", () => {
    const { result } = renderHook(() => useAttributeStatusBadge());
    const badge = result.current("required", {
      isSatisfied: false,
      isUnsatisfied: true,
      executionStatus: "skipped",
    });

    expect(badge).not.toBeNull();
    expect(badge?.props.className).toContain("failed");
  });

  it("renders required failed status", () => {
    const { result } = renderHook(() => useAttributeStatusBadge());
    const badge = result.current("required", {
      isSatisfied: false,
      executionStatus: "failed",
    });

    expect(badge).not.toBeNull();
    expect(badge?.props.className).toContain("failed");
  });

  it("renders optional skipped status", () => {
    const { result } = renderHook(() => useAttributeStatusBadge());
    const badge = result.current("optional", {
      isSatisfied: false,
      executionStatus: "skipped",
    });

    expect(badge).not.toBeNull();
    expect(badge?.props.className).toContain("skipped");
  });

  it("renders optional satisfied status", () => {
    const { result } = renderHook(() => useAttributeStatusBadge());
    const badge = result.current("optional", {
      isSatisfied: true,
      executionStatus: "active",
    });

    expect(badge).not.toBeNull();
    expect(badge?.props.className).toContain("satisfied");
  });

  it("renders optional progress before execution decision when a candidate value is available", () => {
    const { result } = renderHook(() => useAttributeStatusBadge());
    const badge = result.current("optional", {
      isSatisfied: false,
      isAvailable: true,
    });

    expect(badge).not.toBeNull();
    expect(badge?.props.className).toContain("progress");
  });

  it("renders optional pending before execution decision even when defaulted", () => {
    const { result } = renderHook(() => useAttributeStatusBadge());
    const badge = result.current("optional", {
      isSatisfied: false,
      wasDefaulted: true,
    });

    expect(badge).not.toBeNull();
    expect(badge?.props.className).toContain("pending");
  });

  it("renders optional defaulted status", () => {
    const { result } = renderHook(() => useAttributeStatusBadge());
    const badge = result.current("optional", {
      isSatisfied: true,
      executionStatus: "active",
      wasDefaulted: true,
    });

    expect(badge).not.toBeNull();
    expect(badge?.props.className).toContain("defaulted");
  });

  it("marks an omitted optional input after the Step starts", () => {
    const { result } = renderHook(() => useAttributeStatusBadge());
    const badge = result.current("optional", {
      isSatisfied: false,
      executionStatus: "active",
    });

    expect(badge?.props.status).toBe("omitted");
  });

  it.each(["const", "meta", "feed"] as const)(
    "renders %s flow start status",
    (argType) => {
      const { result } = renderHook(() => useAttributeStatusBadge());
      const badge = result.current(argType, {
        isSatisfied: true,
        executionStatus: "active",
      });

      expect(badge?.props.className).toContain("flowStart");
    }
  );

  it("renders flow start before execution", () => {
    const { result } = renderHook(() => useAttributeStatusBadge());
    const badge = result.current("feed", { isSatisfied: false });

    expect(badge?.props.className).toContain("flowStart");
  });

  it.each(["failed", "skipped"])(
    "shows published Metrics for a %s Step",
    (executionStatus) => {
      const { result } = renderHook(() => useAttributeStatusBadge());
      render(
        result.current("metric", {
          executionStatus,
          isWinner: true,
          isSatisfied: false,
        })
      );
      expect(
        screen.getByRole("img", {
          name: t("liveStep.attributeStatus.published"),
        })
      ).toBeInTheDocument();
    }
  );

  it.each(["const", "feed", "meta"] as const)(
    "uses the skipped label for %s",
    (role) => {
      const { result } = renderHook(() => useAttributeStatusBadge());
      render(
        result.current(role, { executionStatus: "skipped", isSatisfied: false })
      );
      expect(
        screen.getByRole("img", {
          name: t("liveStep.attributeStatus.skipped"),
        })
      ).toBeInTheDocument();
    }
  );

  it("renders const skipped status", () => {
    const { result } = renderHook(() => useAttributeStatusBadge());
    const badge = result.current("const", {
      isSatisfied: false,
      executionStatus: "skipped",
    });

    expect(badge).not.toBeNull();
    expect(badge?.props.className).toContain("skipped");
  });

  it("renders output winner status", () => {
    const { result } = renderHook(() => useAttributeStatusBadge());
    const badge = result.current("output", {
      isSatisfied: false,
      executionStatus: "completed",
      isWinner: true,
    });

    expect(badge).not.toBeNull();
    expect(badge?.props.className).toContain("satisfied");
  });

  it("renders output non-winner status", () => {
    const { result } = renderHook(() => useAttributeStatusBadge());
    const badge = result.current("output", {
      isSatisfied: false,
      executionStatus: "completed",
      isWinner: false,
    });

    expect(badge).not.toBeNull();
    expect(badge?.props.className).toContain("not-winner");
  });

  it("renders output failed status", () => {
    const { result } = renderHook(() => useAttributeStatusBadge());
    const badge = result.current("output", {
      isSatisfied: false,
      executionStatus: "failed",
    });

    expect(badge).not.toBeNull();
    expect(badge?.props.className).toContain("skipped");
  });

  it("renders output active status", () => {
    const { result } = renderHook(() => useAttributeStatusBadge());
    const badge = result.current("output", {
      isSatisfied: false,
      executionStatus: "active",
    });

    expect(badge).not.toBeNull();
    expect(badge?.props.className).toContain("pending");
  });

  it("renders output placeholder when no status", () => {
    const { result } = renderHook(() => useAttributeStatusBadge());
    const badge = result.current("output", { isSatisfied: false });

    expect(badge).not.toBeNull();
    expect(badge?.props.className).toContain("placeholder");
  });

  it("memoizes the returned function", () => {
    const { result, rerender } = renderHook(() => useAttributeStatusBadge());
    const firstFunction = result.current;

    rerender();

    expect(result.current).toBe(firstFunction);
  });
});
