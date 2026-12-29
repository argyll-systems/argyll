import { AttributeRole, Step, StepStatus } from "@/app/api";
import {
  activeGoalSet,
  addGoal,
  currentGoalScope,
  currentGoalSet,
  formatGoals,
  nonEmptyGoalSets,
  toggleGoal,
  upstreamSteps,
  withActiveGoalSet,
} from "./goalSets";

const STOCK_RESERVATION = "stock-reservation";
const NOTIFICATION_SENDER = "notification-sender";
const ELIGIBILITY_CHECKER = "eligibility-checker";

export const goalSetSteps: Step[] = [
  {
    id: STOCK_RESERVATION,
    name: "Stock Reservation",
    type: "service",
    attributes: {
      reservation: { role: AttributeRole.Output },
    },
  },
  {
    id: NOTIFICATION_SENDER,
    name: "Notification Sender",
    type: "service",
    attributes: {
      reservation: {
        role: AttributeRole.Required,
      },
      notified: { role: AttributeRole.Output },
    },
  },
  {
    id: ELIGIBILITY_CHECKER,
    name: "Eligibility Checker",
    type: "service",
    attributes: {
      eligible: { role: AttributeRole.Output },
    },
  },
];

describe("goalSets", () => {
  test("upstream exclusions stay within one AND-set", () => {
    expect(
      upstreamSteps(goalSetSteps, [NOTIFICATION_SENDER]).has(STOCK_RESERVATION)
    ).toBe(true);
    expect(
      upstreamSteps(goalSetSteps, [ELIGIBILITY_CHECKER]).has(STOCK_RESERVATION)
    ).toBe(false);
  });

  test("adding a downstream goal prunes its upstream goal", () => {
    expect(
      addGoal(goalSetSteps, [STOCK_RESERVATION], NOTIFICATION_SENDER)
    ).toEqual([NOTIFICATION_SENDER]);
    expect(
      addGoal(goalSetSteps, [ELIGIBILITY_CHECKER], STOCK_RESERVATION)
    ).toEqual([ELIGIBILITY_CHECKER, STOCK_RESERVATION]);
  });

  test("scopes to the first Goal set that has not failed", () => {
    const sets = [[NOTIFICATION_SENDER], [ELIGIBILITY_CHECKER]];
    const scope = (status: StepStatus, error_message?: string) => {
      const step_id = NOTIFICATION_SENDER;
      const exec = { step_id, status, error_message } as any;
      const current = currentGoalSet(sets, new Map([[step_id, exec]]));
      return currentGoalScope(goalSetSteps, current);
    };

    expect(currentGoalScope(goalSetSteps, currentGoalSet(sets))).toEqual(
      new Set([NOTIFICATION_SENDER, STOCK_RESERVATION])
    );
    expect(scope("completed")).toEqual(
      new Set([NOTIFICATION_SENDER, STOCK_RESERVATION])
    );
    expect(scope("failed")).toEqual(new Set([ELIGIBILITY_CHECKER]));
    expect(scope("skipped", "required match did not match")).toEqual(
      new Set([ELIGIBILITY_CHECKER])
    );
    expect(scope("skipped", "predicate")).toEqual(
      new Set([NOTIFICATION_SENDER, STOCK_RESERVATION])
    );
  });

  test("scopes to every Step once all Goal sets fail", () => {
    const execs = [NOTIFICATION_SENDER, ELIGIBILITY_CHECKER].map(
      (step_id) => ({ step_id, status: "failed" }) as any
    );
    const current = currentGoalSet(
      [[NOTIFICATION_SENDER], [ELIGIBILITY_CHECKER]],
      new Map(execs.map((exec) => [exec.step_id, exec]))
    );
    expect(currentGoalScope(goalSetSteps, current)).toEqual(
      new Set(goalSetSteps.map((step) => step.id))
    );
  });

  test("toggles goals in a set", () => {
    expect(toggleGoal(goalSetSteps, ["a", "b"], "a")).toEqual(["b"]);
    expect(toggleGoal(goalSetSteps, ["a"], "b")).toEqual(["a", "b"]);
  });

  test("edits only the last set", () => {
    expect(activeGoalSet([])).toEqual([]);
    expect(activeGoalSet([["a"], ["b"]])).toEqual(["b"]);
    expect(withActiveGoalSet([], ["a"])).toEqual([["a"]]);
    expect(withActiveGoalSet([["a"], []], ["b"])).toEqual([["a"], ["b"]]);
    expect(nonEmptyGoalSets([["a"], []])).toEqual([["a"]]);
    expect(formatGoals([["a", "b"], ["c"]])).toBe("a, b ELSE c");
  });
});
