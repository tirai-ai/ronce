import ELK, { type ElkNode } from "elkjs/lib/elk.bundled.js";
import type {
  ScratchpadAnnotation,
  ScratchpadDocument,
  ScratchpadEdge,
  ScratchpadNode,
  ScratchpadZone,
} from "./scratchpad-types";

const elk = new ELK();

export interface Size {
  width: number;
  height: number;
}

export interface ScratchpadPoint {
  x: number;
  y: number;
}

export interface PositionedScratchpadNode {
  node: ScratchpadNode;
  x: number;
  y: number;
  width: number;
  height: number;
  pinned: boolean;
}

export interface PositionedScratchpadZone {
  zone: ScratchpadZone;
  x: number;
  y: number;
  width: number;
  height: number;
}

export interface PositionedScratchpadAnnotation {
  annotation: ScratchpadAnnotation;
  x: number;
  y: number;
  width: number;
  height: number;
}

export interface ScratchpadCanvasLayout {
  nodes: PositionedScratchpadNode[];
  zones: PositionedScratchpadZone[];
  annotations: PositionedScratchpadAnnotation[];
  edgeRoutes: Record<string, ScratchpadPoint[]>;
  width: number;
  height: number;
}

const clamp = (n: number, min: number, max: number) => Math.max(min, Math.min(max, n));

// Estimate card geometry before React Flow has rendered. Width is derived
// from the longest text line; height grows one row per detail line. These
// values intentionally mirror the compact blueprint typography used by the
// scratchpad node renderer.
export function estimateNodeSize(node: ScratchpadNode): Size {
  const lines = [node.title, node.subtitle ?? "", ...(node.details ?? []).map((d) => d.text)];
  const longest = Math.max(...lines.map((s) => s.length), 8);
  // The type badge consumes header width even when the detail lines are
  // short. Size titles independently so compact cards do not truncate them.
  const width = clamp(
    Math.round(Math.max(longest * 6.8 + 42, node.title.length * 7 + 92)),
    node.type === "actor" ? 148 : 176,
    330,
  );
  const details = node.details?.length ?? 0;
  const height = clamp(42 + (node.subtitle ? 14 : 0) + details * 15 + 14, 62, 260);
  return { width, height };
}

export function estimateAnnotationSize(annotation: ScratchpadAnnotation, width = 420): Size {
  const charsPerLine = Math.max(24, Math.floor((width - 34) / 6.5));
  // Annotation bodies use whitespace-pre-wrap. Count explicit newlines as
  // their own rows before estimating word-wrap rows within each paragraph.
  const wrapped = annotation.body
    .split(/\r?\n/)
    .reduce((rows, line) => rows + Math.max(1, Math.ceil(line.length / charsPerLine)), 0);
  const titleCharsPerLine = Math.max(16, Math.floor((width - 34) / 7));
  const titleRows = annotation.title
    ? Math.max(1, Math.ceil(annotation.title.length / titleCharsPerLine))
    : 0;
  const title = titleRows ? 4 + titleRows * 16 : 0;
  return {
    width,
    height: Math.max(54, 18 + title + wrapped * 15 + 14),
  };
}

function finitePin(value: unknown): value is { x: number; y: number } {
  if (!value || typeof value !== "object") return false;
  const pin = value as { x?: unknown; y?: unknown };
  return (
    typeof pin.x === "number" &&
    typeof pin.y === "number" &&
    Number.isFinite(pin.x) &&
    Number.isFinite(pin.y)
  );
}

function orderPlacement<T extends { placement?: { order?: number } }>(items: T[]): T[] {
  return items.toSorted((a, b) => (a.placement?.order ?? 500) - (b.placement?.order ?? 500));
}

// Node placement hints are intentionally editorial rather than exact
// coordinates. In a right-directed layered graph, order influences the
// top-to-bottom model order within a layer; top/bottom bias that order and
// left/right map to ELK's first/last-layer constraints. Edge connectivity
// still wins when hints conflict with the graph shape.
function nodeModelOrder(node: ScratchpadNode): number {
  const order = node.placement?.order ?? 500;
  if (node.placement?.region === "top") return order - 1000;
  if (node.placement?.region === "bottom") return order + 1000;
  return order;
}

function nodeLayoutOptions(node: ScratchpadNode): Record<string, string> | undefined {
  if (node.placement?.region === "left") {
    return { "elk.layered.layering.layerConstraint": "FIRST" };
  }
  if (node.placement?.region === "right") {
    return { "elk.layered.layering.layerConstraint": "LAST" };
  }
  return undefined;
}

function inModelOrder(items: ScratchpadNode[]): ScratchpadNode[] {
  return items.toSorted((a, b) => nodeModelOrder(a) - nodeModelOrder(b));
}

function deriveZonesAndAnnotations(
  nodes: PositionedScratchpadNode[],
  zoneSpecs: ScratchpadZone[],
  annotationSpecs: ScratchpadAnnotation[],
): { zones: PositionedScratchpadZone[]; annotations: PositionedScratchpadAnnotation[] } {
  const annotations: PositionedScratchpadAnnotation[] = [];
  const zones: PositionedScratchpadZone[] = [];
  const allMaxX = Math.max(...nodes.map((n) => n.x + n.width), 800);
  const allMaxY = Math.max(...nodes.map((n) => n.y + n.height), 480);
  const allMinX = Math.min(...nodes.map((n) => n.x), 0);

  for (const zone of zoneSpecs) {
    const members = nodes.filter((n) => n.node.zone === zone.id);
    const zoneAnnotations = orderPlacement(annotationSpecs.filter((a) => a.zone === zone.id));
    if (members.length === 0 && zoneAnnotations.length === 0) continue;

    let x0 = members.length ? Math.min(...members.map((n) => n.x)) - 24 : allMinX;
    let x1 = members.length ? Math.max(...members.map((n) => n.x + n.width)) + 24 : allMinX + 560;
    let y0 = members.length ? Math.min(...members.map((n) => n.y)) - 46 : 0;
    let y1 = members.length ? Math.max(...members.map((n) => n.y + n.height)) + 24 : 260;

    for (const annotation of zoneAnnotations) {
      const region = annotation.placement?.region ?? "bottom";
      const width = clamp(x1 - x0 - 48, 280, 620);
      const size = estimateAnnotationSize(annotation, width);
      let x = x0 + 24;
      let y = y1;
      if (region === "top") {
        // Expand the boundary upward so the callout sits above member nodes
        // instead of overlapping them. The label remains above the callout.
        y0 -= size.height + 18;
        y = y0 + 40;
      } else {
        // auto/bottom/left/right currently use the editorially safest
        // placement: stacked inside the lower boundary.
        y = y1;
        y1 += size.height + 18;
      }
      if (region === "right") x = x1 - width - 24;
      annotations.push({ annotation, x, y, width: size.width, height: size.height });
    }

    zones.push({
      zone,
      x: x0,
      y: y0,
      width: x1 - x0,
      height: y1 - y0,
    });
  }

  const unzoned = orderPlacement(annotationSpecs.filter((a) => !a.zone));
  let y = allMaxY + 44;
  for (const annotation of unzoned) {
    const width = clamp(Math.min(620, allMaxX - allMinX - 32), 320, 620);
    const size = estimateAnnotationSize(annotation, width);
    annotations.push({ annotation, x: allMinX + 16, y, width: size.width, height: size.height });
    y += size.height + 18;
  }

  return { zones, annotations };
}

const layeredSpacingOptions = {
  "elk.layered.spacing.nodeNodeBetweenLayers": "72",
  "elk.spacing.nodeNode": "42",
  "elk.spacing.edgeNode": "30",
  "elk.spacing.edgeEdge": "22",
  "elk.layered.spacing.edgeNodeBetweenLayers": "30",
  "elk.layered.spacing.edgeEdgeBetweenLayers": "22",
};

type Box = Pick<PositionedScratchpadNode, "x" | "y" | "width" | "height">;

const ROUTE_CLEARANCE = 10;

// Counts axis-aligned segment/box overlaps, with the box inflated by the
// clearance so routes do not hug cards.
function segmentCrossings(points: ScratchpadPoint[], boxes: Box[]): number {
  let hits = 0;
  for (let i = 1; i < points.length; i++) {
    const a = points[i - 1];
    const b = points[i];
    for (const box of boxes) {
      if (
        Math.max(a.x, b.x) > box.x - ROUTE_CLEARANCE &&
        Math.min(a.x, b.x) < box.x + box.width + ROUTE_CLEARANCE &&
        Math.max(a.y, b.y) > box.y - ROUTE_CLEARANCE &&
        Math.min(a.y, b.y) < box.y + box.height + ROUTE_CLEARANCE
      ) {
        hits++;
      }
    }
  }
  return hits;
}

function polylineLength(points: ScratchpadPoint[]): number {
  let total = 0;
  for (let i = 1; i < points.length; i++) {
    total += Math.abs(points[i].x - points[i - 1].x) + Math.abs(points[i].y - points[i - 1].y);
  }
  return total;
}

// Candidate positions for the middle leg of an orthogonal route: the centre
// of the span plus a clearance-offset edge of every relevant obstacle.
function channelCandidates(from: number, to: number, boxes: Box[], axis: "x" | "y"): number[] {
  const channels = [(from + to) / 2];
  for (const box of boxes) {
    const start = axis === "x" ? box.x : box.y;
    const end = start + (axis === "x" ? box.width : box.height);
    channels.push(start - ROUTE_CLEARANCE * 2, end + ROUTE_CLEARANCE * 2);
  }
  return channels;
}

// Routes an edge between two boxes with at most three orthogonal legs. The
// horizontal shape leaves through the facing sides; the vertical shape
// leaves through any top/bottom combination, so a U-shaped detour around a
// node on a straight line is available. The candidate with the fewest
// obstacle crossings wins, then the shortest length.
function routeAroundBoxes(source: Box, target: Box, obstacles: Box[]): ScratchpadPoint[] {
  const sCx = source.x + source.width / 2;
  const sCy = source.y + source.height / 2;
  const tCx = target.x + target.width / 2;
  const tCy = target.y + target.height / 2;
  const candidates: ScratchpadPoint[][] = [];

  const dirX = tCx >= sCx ? 1 : -1;
  const startX = dirX > 0 ? source.x + source.width : source.x;
  const endX = dirX > 0 ? target.x : target.x + target.width;
  const gapLo = Math.min(startX, endX);
  const gapHi = Math.max(startX, endX);
  if ((endX - startX) * dirX > 0) {
    const rows = obstacles.filter(
      (box) =>
        box.y < Math.max(sCy, tCy) + ROUTE_CLEARANCE &&
        box.y + box.height > Math.min(sCy, tCy) - ROUTE_CLEARANCE,
    );
    for (const cx of channelCandidates(gapLo, gapHi, rows, "x")) {
      if (cx <= gapLo || cx >= gapHi) continue;
      candidates.push([
        { x: startX, y: sCy },
        { x: cx, y: sCy },
        { x: cx, y: tCy },
        { x: endX, y: tCy },
      ]);
    }
  }

  const columns = obstacles.filter(
    (box) =>
      box.x < Math.max(sCx, tCx) + ROUTE_CLEARANCE &&
      box.x + box.width > Math.min(sCx, tCx) - ROUTE_CLEARANCE,
  );
  for (const startY of [source.y, source.y + source.height]) {
    for (const endY of [target.y, target.y + target.height]) {
      for (const cy of channelCandidates(startY, endY, columns, "y")) {
        candidates.push([
          { x: sCx, y: startY },
          { x: sCx, y: cy },
          { x: tCx, y: cy },
          { x: tCx, y: endY },
        ]);
      }
    }
  }

  let best = candidates[0];
  let bestScore = Infinity;
  for (const points of candidates) {
    const score = segmentCrossings(points, obstacles) * 1e6 + polylineLength(points);
    if (score < bestScore) {
      best = points;
      bestScore = score;
    }
  }
  return best;
}

// Human pins move nodes after ELK has routed the graph. ELK's sections are
// still valid only when both endpoints are at their automatic positions and
// no moved node sits on the path. Every other edge is routed again against
// the current node boxes.
function routeEdges(
  edges: ScratchpadEdge[],
  nodes: PositionedScratchpadNode[],
  elkRoutes: Record<string, ScratchpadPoint[]>,
): Record<string, ScratchpadPoint[]> {
  const byId = new Map(nodes.map((n) => [n.node.id, n]));
  const routes: Record<string, ScratchpadPoint[]> = {};
  for (const edge of edges) {
    const source = byId.get(edge.source);
    const target = byId.get(edge.target);
    if (!source || !target) continue;
    const obstacles = nodes.filter((n) => n !== source && n !== target);
    const elkRoute = elkRoutes[edge.id];
    const clear =
      elkRoute && !source.pinned && !target.pinned && segmentCrossings(elkRoute, obstacles) === 0;
    routes[edge.id] = clear ? elkRoute : routeAroundBoxes(source, target, obstacles);
  }
  return routes;
}

// computeScratchpadLayout runs ELK over the semantic graph, then applies
// human pins as absolute visual overrides. Zones are derived boundaries
// rather than React Flow parents, which is deliberate: dragging a node out
// of a zone changes only presentation and never semantic zone membership.
export async function computeScratchpadLayout(
  document: ScratchpadDocument,
): Promise<ScratchpadCanvasLayout> {
  const specs = new Map(document.nodes.map((node) => [node.id, estimateNodeSize(node)]));
  const zoneMembers = new Map<string, ScratchpadNode[]>();
  for (const zone of document.zones ?? []) zoneMembers.set(zone.id, []);
  const unzoned: ScratchpadNode[] = [];
  for (const node of document.nodes) {
    if (node.zone && zoneMembers.has(node.zone)) {
      zoneMembers.get(node.zone)!.push(node);
    } else {
      unzoned.push(node);
    }
  }
  const elkNode = (node: ScratchpadNode): ElkNode => ({
    id: node.id,
    width: specs.get(node.id)!.width,
    height: specs.get(node.id)!.height,
    layoutOptions: nodeLayoutOptions(node),
  });
  const zoneChildren: ElkNode[] = (document.zones ?? [])
    .map((zone) => ({ zone, members: zoneMembers.get(zone.id) ?? [] }))
    .filter(({ members }) => members.length > 0)
    .map(({ zone, members }) => ({
      id: `zone:${zone.id}`,
      layoutOptions: {
        "elk.padding": "[top=50,left=24,bottom=24,right=24]",
        // Spacing does not inherit into compound children in ELK. Repeat it
        // here or cards inside zones silently fall back to 20px layer gaps.
        ...layeredSpacingOptions,
      },
      children: inModelOrder(members).map(elkNode),
    }));
  const graph: ElkNode = {
    id: "root",
    layoutOptions: {
      "elk.algorithm": "layered",
      "elk.direction": "RIGHT",
      // Model order is supported at the root but explicitly rejected inside
      // INCLUDE_CHILDREN nested graphs, so only the root enables it.
      "elk.layered.considerModelOrder.strategy": "NODES_AND_EDGES",
      "elk.edgeRouting": "ORTHOGONAL",
      // Compound zones let ELK understand inside/outside placement. React
      // Flow still receives flat absolute coordinates; pins can visually move
      // a node out of a zone without changing semantic membership.
      "elk.hierarchyHandling": "INCLUDE_CHILDREN",
      ...layeredSpacingOptions,
      "elk.separateConnectedComponents": "true",
      "elk.spacing.componentComponent": "64",
    },
    children: [...zoneChildren, ...inModelOrder(unzoned).map(elkNode)],
    // Edge labels are rendered by React Flow at the routed midpoint. They
    // are deliberately not passed to ELK: long labels such as
    // "include / require" otherwise inflate horizontal layer spacing and
    // make posters sparse enough to become illegible.
    edges: (document.edges ?? []).map((edge) => ({
      id: edge.id,
      sources: [edge.source],
      targets: [edge.target],
    })),
  };
  const result = await elk.layout(graph);
  const positions = new Map<string, { x: number; y: number }>();
  const containerOffsets = new Map<string, { x: number; y: number }>([["root", { x: 0, y: 0 }]]);
  const flatten = (children: ElkNode[] | undefined, offsetX: number, offsetY: number) => {
    for (const child of children ?? []) {
      const x = offsetX + (child.x ?? 0);
      const y = offsetY + (child.y ?? 0);
      if (child.children?.length) {
        containerOffsets.set(child.id, { x, y });
        flatten(child.children, x, y);
      } else {
        positions.set(child.id, { x, y });
      }
    }
  };
  flatten(result.children, 0, 0);

  // ELK edge sections are expressed in the coordinate system of their
  // container (root for cross-boundary edges, the compound zone for edges
  // contained in it). Convert them once to the flat absolute coordinate
  // system used by React Flow. Keeping ELK's orthogonal route is important:
  // unlike a simple smooth-step midpoint path, it routes around sibling
  // cards instead of cutting through them.
  const elkRoutes: Record<string, ScratchpadPoint[]> = {};
  for (const edge of result.edges ?? []) {
    if (!edge.id || !edge.sections?.length) continue;
    const offset = containerOffsets.get(edge.container ?? "root") ?? { x: 0, y: 0 };
    const points: ScratchpadPoint[] = [];
    const push = (point: { x: number; y: number }) => {
      const absolute = { x: point.x + offset.x, y: point.y + offset.y };
      const previous = points.at(-1);
      if (!previous || previous.x !== absolute.x || previous.y !== absolute.y) {
        points.push(absolute);
      }
    };
    for (const section of edge.sections) {
      push(section.startPoint);
      for (const bend of section.bendPoints ?? []) push(bend);
      push(section.endPoint);
    }
    if (points.length >= 2) elkRoutes[edge.id] = points;
  }
  const pins = document.layout?.pins ?? {};
  const nodes = document.nodes.map((node) => {
    const size = specs.get(node.id)!;
    const auto = positions.get(node.id) ?? { x: 0, y: 0 };
    const pin = pins[node.id];
    const pinned = finitePin(pin);
    return {
      node,
      x: pinned ? pin.x : auto.x,
      y: pinned ? pin.y : auto.y,
      width: size.width,
      height: size.height,
      pinned,
    };
  });
  const edgeRoutes = routeEdges(document.edges ?? [], nodes, elkRoutes);
  const derived = deriveZonesAndAnnotations(
    nodes,
    document.zones ?? [],
    document.annotations ?? [],
  );
  const maxX = Math.max(
    ...nodes.map((n) => n.x + n.width),
    ...derived.zones.map((z) => z.x + z.width),
    ...derived.annotations.map((a) => a.x + a.width),
    0,
  );
  const maxY = Math.max(
    ...nodes.map((n) => n.y + n.height),
    ...derived.zones.map((z) => z.y + z.height),
    ...derived.annotations.map((a) => a.y + a.height),
    0,
  );
  return {
    nodes,
    zones: derived.zones,
    annotations: derived.annotations,
    edgeRoutes,
    width: maxX,
    height: maxY,
  };
}
