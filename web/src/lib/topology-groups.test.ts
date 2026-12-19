import { describe, expect, it } from "vitest";
import { flowGroups } from "./topology-groups";
import type { OSILayer } from "./types";

describe("flowGroups", () => {
  it("separates unrelated infrastructure groups while keeping shared dependency members together", () => {
    const layers = new Map<string, OSILayer>([
      ["biznet", "infra"],
      ["server-a", "L3"],
      ["server-b", "L3"],
      ["tritya-cluster", "L3"],
      ["tritya-server", "L3"],
      ["app", "L7"],
    ]);
    const edges = [
      { id: "1", source: "biznet", target: "server-a", label: "contains" },
      { id: "2", source: "server-b", target: "biznet", label: "depends_on" },
      { id: "3", source: "tritya-cluster", target: "tritya-server", label: "contains" },
      { id: "4", source: "app", target: "server-a", label: "depends_on" },
      { id: "5", source: "app", target: "tritya-server", label: "depends_on" },
      { id: "6", source: "biznet", target: "tritya-server", label: "contains" },
    ];
    expect(flowGroups(layers, edges)).toEqual([
      { layer: "infra", members: ["biznet"] },
      { layer: "L3", members: ["server-a", "server-b"] },
      { layer: "L3", members: ["tritya-cluster", "tritya-server"] },
      { layer: "L7", members: ["app"] },
    ]);
  });
});
