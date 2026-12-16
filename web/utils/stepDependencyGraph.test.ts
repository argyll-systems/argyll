import { AttributeRole, Step } from "@/app/api";
import {
  buildLinkedAttributes,
  buildOutputProducerMap,
} from "./stepDependencyGraph";

const step = (id: string, attributes: Step["attributes"]): Step => ({
  id,
  name: id,
  type: "script",
  attributes,
});

describe("buildLinkedAttributes", () => {
  test("links producer and consumer, skips unconnected outputs", () => {
    const steps = [
      step("a", {
        shared: { role: AttributeRole.Output },
        lone: { role: AttributeRole.Output },
        loop: { role: AttributeRole.Output },
      }),
      step("b", {
        shared: { role: AttributeRole.Required },
        loop: { role: AttributeRole.Required },
      }),
    ];
    const linked = buildLinkedAttributes(steps, buildOutputProducerMap(steps));

    expect([...(linked.get("a") ?? [])].sort()).toEqual(["loop", "shared"]);
    expect([...(linked.get("b") ?? [])].sort()).toEqual(["loop", "shared"]);
  });

  test("ignores a step that only consumes its own output", () => {
    const steps = [
      step("a", {
        x: { role: AttributeRole.Output },
      }),
      step("c", {
        x: { role: AttributeRole.Output },
        y: { role: AttributeRole.Required },
      }),
    ];
    const linked = buildLinkedAttributes(steps, buildOutputProducerMap(steps));
    expect(linked.size).toBe(0);
  });
});
