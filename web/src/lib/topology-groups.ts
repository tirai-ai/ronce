import type { Edge } from "@xyflow/react";
import type { OSILayer } from "./types";

// Preserve same-layer connected groups, then collect otherwise isolated resources
// that share a direct infrastructure dependency.
export function flowGroups(layers: Map<string, OSILayer>, edges: Edge[]) {
  const neighbors = new Map<string, string[]>();
  const upstreamMembers = new Map<string, Map<OSILayer, string>>();
  for (const id of layers.keys()) neighbors.set(id, []);

  const connect = (a: string, b: string) => {
    neighbors.get(a)?.push(b);
    neighbors.get(b)?.push(a);
  };

  for (const edge of edges) {
    const sourceLayer = layers.get(edge.source);
    const targetLayer = layers.get(edge.target);
    if (!sourceLayer || !targetLayer) continue;
    if (sourceLayer === targetLayer) connect(edge.source, edge.target);
  }

  const isolated = new Set(
    [...neighbors].filter(([, links]) => links.length === 0).map(([id]) => id),
  );
  for (const edge of edges) {
    const sourceLayer = layers.get(edge.source);
    const targetLayer = layers.get(edge.target);
    if (!sourceLayer || !targetLayer || sourceLayer === targetLayer) continue;

    const containment = edge.label === "contains" || edge.label === "hosts";
    if (!containment && edge.label !== "depends_on") continue;
    const provider = containment ? edge.source : edge.target;
    const member = containment ? edge.target : edge.source;
    if (!isolated.has(member)) continue;
    const layer = containment ? targetLayer : sourceLayer;
    const firstByLayer = upstreamMembers.get(provider) ?? new Map<OSILayer, string>();
    const first = firstByLayer.get(layer);
    if (first) connect(first, member);
    else firstByLayer.set(layer, member);
    upstreamMembers.set(provider, firstByLayer);
  }

  const visited = new Set<string>();
  const groups: { layer: OSILayer; members: string[] }[] = [];
  for (const [id, layer] of layers) {
    if (visited.has(id)) continue;
    const members = [id];
    visited.add(id);
    for (let i = 0; i < members.length; i++) {
      for (const neighbor of neighbors.get(members[i]) ?? []) {
        if (visited.has(neighbor)) continue;
        visited.add(neighbor);
        members.push(neighbor);
      }
    }
    groups.push({ layer, members });
  }
  return groups;
}
