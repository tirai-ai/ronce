import { describe, expect, it } from "vitest";
import {
  computeScratchpadLayout,
  estimateAnnotationSize,
  estimateNodeSize,
} from "./scratchpad-layout";
import type { ScratchpadDocument, ScratchpadNode } from "./scratchpad-types";

function node(id: string, zone?: string): ScratchpadNode {
  return {
    id,
    type: id === "browser" ? "actor" : id === "postgres" ? "database" : "process",
    title: id,
    zone,
    details: [{ text: `detail for ${id}` }],
  };
}

function documentWith(pin?: Record<string, { x: number; y: number }>): ScratchpadDocument {
  return {
    schema_version: 1,
    meta: { title: "Layout test" },
    zones: [{ id: "host", type: "host", label: "Host boundary", tone: "amber" }],
    nodes: [node("browser"), node("nginx", "host"), node("php-fpm", "host"), node("postgres")],
    edges: [
      { id: "browser-nginx", source: "browser", target: "nginx", type: "request" },
      { id: "nginx-fpm", source: "nginx", target: "php-fpm", type: "request" },
      { id: "fpm-postgres", source: "php-fpm", target: "postgres", type: "data" },
    ],
    annotations: [
      {
        id: "warning",
        type: "warning",
        zone: "host",
        title: "Warning",
        body: "A zone-local warning annotation",
      },
    ],
    layout: { mode: "auto", pins: pin },
  };
}

describe("estimateNodeSize", () => {
  it("grows with content while staying within bounded card geometry", () => {
    const small = estimateNodeSize({ id: "a", type: "actor", title: "A" });
    const large = estimateNodeSize({
      id: "b",
      type: "process",
      title: "A much longer service title",
      subtitle: "subtitle",
      details: [{ text: "one" }, { text: "two" }, { text: "three" }],
    });
    expect(large.width).toBeGreaterThan(small.width);
    expect(large.height).toBeGreaterThan(small.height);
    expect(large.width).toBeLessThanOrEqual(330);
    expect(large.height).toBeLessThanOrEqual(260);

    const single = estimateAnnotationSize({ id: "a", type: "note", body: "x".repeat(80) });
    const multiline = estimateAnnotationSize({
      id: "a",
      type: "note",
      body: `${"x".repeat(80)}\n${"x".repeat(80)}`,
    });
    expect(multiline.height).toBeGreaterThan(single.height);

    const untitled = estimateAnnotationSize({ id: "a", type: "note", body: "body" }, 280);
    const longTitle = estimateAnnotationSize(
      { id: "a", type: "note", title: "A long wrapping operational decision title", body: "body" },
      280,
    );
    expect(longTitle.height).toBeGreaterThan(untitled.height);
  });
});

describe("computeScratchpadLayout", () => {
  it("uses compound zone-aware placement and derives zone/annotation bounds", async () => {
    const layout = await computeScratchpadLayout(documentWith());
    const byId = new Map(layout.nodes.map((n) => [n.node.id, n]));
    const browser = byId.get("browser")!;
    const nginx = byId.get("nginx")!;
    const fpm = byId.get("php-fpm")!;
    const postgres = byId.get("postgres")!;
    const zone = layout.zones.find((z) => z.zone.id === "host")!;

    expect(browser.x).toBeLessThan(nginx.x);
    expect(nginx.x).toBeLessThan(fpm.x);
    expect(nginx.x).toBeGreaterThanOrEqual(zone.x);
    expect(fpm.x + fpm.width).toBeLessThanOrEqual(zone.x + zone.width);
    expect(postgres.x).toBeGreaterThan(zone.x + zone.width - 1);

    // Compound-zone edge sections are emitted in zone-relative coordinates
    // by ELK. The layout contract exposes flat absolute React Flow points;
    // otherwise edges inside zones are offset diagonally from their cards.
    const route = layout.edgeRoutes["nginx-fpm"];
    expect(route.length).toBeGreaterThanOrEqual(2);
    expect(route[0].x).toBeCloseTo(nginx.x + nginx.width, 3);
    expect(route.at(-1)!.x).toBeCloseTo(fpm.x, 3);

    const annotation = layout.annotations.find((a) => a.annotation.id === "warning")!;
    expect(annotation.x).toBeGreaterThanOrEqual(zone.x);
    expect(annotation.y).toBeGreaterThanOrEqual(zone.y);
    expect(annotation.y + annotation.height).toBeLessThanOrEqual(zone.y + zone.height + 1);
  });

  it("uses placement order as a soft top-to-bottom editorial hint", async () => {
    const doc: ScratchpadDocument = {
      schema_version: 1,
      meta: { title: "Placement order" },
      nodes: [
        { ...node("target-b"), placement: { order: 20 } },
        { ...node("target-a"), placement: { order: 1 } },
        node("source"),
      ],
      edges: [
        { id: "source-a", source: "source", target: "target-a", type: "request" },
        { id: "source-b", source: "source", target: "target-b", type: "request" },
      ],
    };
    const layout = await computeScratchpadLayout(doc);
    const a = layout.nodes.find((n) => n.node.id === "target-a")!;
    const b = layout.nodes.find((n) => n.node.id === "target-b")!;
    expect(a.y).toBeLessThan(b.y);
  });

  it("maps left/right placement hints to first/last layer constraints", async () => {
    const doc: ScratchpadDocument = {
      schema_version: 1,
      meta: { title: "Placement layers" },
      nodes: [
        { ...node("right"), placement: { region: "right" } },
        { ...node("left"), placement: { region: "left" } },
      ],
      // Deliberately inverse the edge direction: the explicit layer hints
      // are editorial constraints and should still win over flow inference.
      edges: [{ id: "right-left", source: "right", target: "left", type: "reference" }],
    };
    const layout = await computeScratchpadLayout(doc);
    const left = layout.nodes.find((n) => n.node.id === "left")!;
    const right = layout.nodes.find((n) => n.node.id === "right")!;
    expect(left.x).toBeLessThan(right.x);
  });

  it("applies human pins as absolute visual overrides and expands zone bounds", async () => {
    const pin = { x: 900, y: 420 };
    const layout = await computeScratchpadLayout(documentWith({ nginx: pin }));
    const nginx = layout.nodes.find((n) => n.node.id === "nginx")!;
    const zone = layout.zones.find((z) => z.zone.id === "host")!;

    expect(nginx.pinned).toBe(true);
    expect(nginx.x).toBe(pin.x);
    expect(nginx.y).toBe(pin.y);
    expect(zone.x + zone.width).toBeGreaterThanOrEqual(pin.x + nginx.width);
    expect(zone.y + zone.height).toBeGreaterThanOrEqual(pin.y + nginx.height);
  });
});

function pairDocument(): ScratchpadDocument {
  return {
    schema_version: 1,
    meta: { title: "Pinned routing" },
    nodes: [node("left"), node("right"), node("guard")],
    edges: [{ id: "left-right", source: "left", target: "right", type: "request" }],
  };
}

describe("edge routing after human pins", () => {
  it("re-routes an edge around a node pinned onto its path", async () => {
    const auto = await computeScratchpadLayout(pairDocument());
    const left = auto.nodes.find((n) => n.node.id === "left")!;
    const guard = auto.nodes.find((n) => n.node.id === "guard")!;
    const centerY = left.height / 2;

    // Left and right sit on one line; the guard is dropped across the middle
    // of that straight path, so every direct route would cut through it.
    const layout = await computeScratchpadLayout({
      ...pairDocument(),
      layout: {
        mode: "auto",
        pins: {
          left: { x: 0, y: 0 },
          right: { x: 800, y: 0 },
          guard: { x: 400 - guard.width / 2, y: centerY - guard.height / 2 },
        },
      },
    });
    const route = layout.edgeRoutes["left-right"];
    const box = layout.nodes.find((n) => n.node.id === "guard")!;

    expect(route.length).toBeGreaterThan(2);
    for (let i = 1; i < route.length; i++) {
      const a = route[i - 1];
      const b = route[i];
      const hits =
        Math.max(a.x, b.x) > box.x &&
        Math.min(a.x, b.x) < box.x + box.width &&
        Math.max(a.y, b.y) > box.y &&
        Math.min(a.y, b.y) < box.y + box.height;
      expect(hits).toBe(false);
    }
  });

  it("starts an edge from the current box of a pinned endpoint", async () => {
    const auto = await computeScratchpadLayout(pairDocument());
    const left = auto.nodes.find((n) => n.node.id === "left")!;
    const pin = { x: left.x, y: left.y + 240 };

    const layout = await computeScratchpadLayout({
      ...pairDocument(),
      layout: { mode: "auto", pins: { left: pin } },
    });
    const route = layout.edgeRoutes["left-right"];
    const moved = layout.nodes.find((n) => n.node.id === "left")!;

    expect(route[0].x).toBeCloseTo(moved.x + moved.width, 3);
    expect(route[0].y).toBeCloseTo(moved.y + moved.height / 2, 3);
  });
});
