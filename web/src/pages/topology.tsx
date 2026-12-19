import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Link, useLocation, useNavigate, useSearch } from "@tanstack/react-router";
import {
  Background,
  BackgroundVariant,
  BaseEdge,
  Controls,
  Handle,
  MarkerType,
  MiniMap,
  Position,
  ReactFlow,
  ReactFlowProvider,
  getSmoothStepPath,
  useEdgesState,
  useInternalNode,
  useNodesInitialized,
  useReactFlow,
  useNodesState,
  type Connection,
  type Edge,
  type EdgeProps,
  type Node,
  type NodeProps,
  type OnConnectEnd,
} from "@xyflow/react";
import "@xyflow/react/dist/style.css";
import ELK, { type ElkNode } from "elkjs/lib/elk.bundled.js";
import {
  Add01Icon,
  ArrowDown01Icon,
  ArrowUp01Icon,
  Layers01Icon,
} from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import { AddRelationshipDialog } from "@/components/add-relationship-dialog";
import { KindBadge, StatusBadge } from "@/components/badges";
import { SearchableSelect } from "@/components/searchable-select";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { api, qs } from "@/lib/api";
import { useMe } from "@/lib/auth";
import { flowGroups } from "@/lib/topology-groups";
import { cn } from "@/lib/utils";
import {
  layerTone,
  OSI_LAYERS,
  type Kind,
  type NeighborResult,
  type OSILayer,
  type Page,
  type Resource,
  type TopologyResult,
} from "@/lib/types";

type RNode = Node<{
  label: string;
  kind: string;
  status: string;
  meta: string;
  tone?: string;
  highlighted?: boolean;
}>;

const NODE_WIDTH = 216;
const NODE_HEIGHT = 76;
const MIN_ZOOM = 0.025;

type Point = { x: number; y: number };
type RoutedEdge = Edge<{
  points: Point[];
  labelPosition: Point;
  sourceOffset: Point;
  targetOffset: Point;
}>;

function TopologyEdge(props: EdgeProps<RoutedEdge>) {
  const { data } = props;
  const source = useInternalNode(props.source)?.internals.positionAbsolute;
  const target = useInternalNode(props.target)?.internals.positionAbsolute;
  // ELK routes begin at the card boundary. React Flow's handle coordinates
  // include the handle's radius, which can incorrectly invalidate a valid route.
  const sourceX = data && source ? source.x + NODE_WIDTH + data.sourceOffset.x : props.sourceX;
  const sourceY = data && source ? source.y + NODE_HEIGHT / 2 + data.sourceOffset.y : props.sourceY;
  const targetX = data && target ? target.x + data.targetOffset.x : props.targetX;
  const targetY = data && target ? target.y + NODE_HEIGHT / 2 + data.targetOffset.y : props.targetY;
  const points = data?.points;
  const start = points?.[0];
  const end = points?.at(-1);
  // Use the computed route until a node is moved manually.
  const routeIsCurrent =
    start &&
    end &&
    Math.hypot(start.x - sourceX, start.y - sourceY) < 1 &&
    Math.hypot(end.x - targetX, end.y - targetY) < 1;
  const [fallbackPath, fallbackX, fallbackY] = getSmoothStepPath({
    ...props,
    sourceX,
    sourceY,
    targetX,
    targetY,
  });
  const path =
    routeIsCurrent && points
      ? points.map((point, i) => `${i === 0 ? "M" : "L"} ${point.x} ${point.y}`).join(" ")
      : fallbackPath;
  return (
    <BaseEdge
      {...props}
      path={path}
      labelX={routeIsCurrent ? data?.labelPosition.x : fallbackX}
      labelY={routeIsCurrent ? data?.labelPosition.y : fallbackY}
    />
  );
}

const edgeTypes = { topology: TopologyEdge };

type GNode = Node<{ label: string; count: number; layer: OSILayer; drilled: boolean }>;

const statusDot: Record<string, string> = {
  active: "bg-emerald-500",
  planned: "bg-sky-500",
  unknown: "bg-amber-500",
  retired: "bg-zinc-500",
};

function ResourceNode({ data, selected, isConnectable }: NodeProps<RNode>) {
  return (
    <div
      className={cn(
        "flex flex-col justify-center rounded-xl border bg-card px-3 text-left shadow-md transition",
        data.tone && cn("border-l-4", data.tone),
        selected
          ? "border-indigo-500 shadow-lg ring-4 ring-indigo-500/15"
          : data.highlighted
            ? "border-indigo-500/80"
            : "border-border hover:border-indigo-500/60",
      )}
      style={{ width: NODE_WIDTH, height: NODE_HEIGHT }}
    >
      <Handle
        type="target"
        position={Position.Left}
        isConnectable={isConnectable}
        className="!size-3 !border-2 !border-card !bg-indigo-500 transition-colors hover:!bg-indigo-300"
      />
      <Handle
        type="source"
        position={Position.Right}
        isConnectable={isConnectable}
        className="!size-3 !border-2 !border-card !bg-indigo-500 transition-colors hover:!bg-indigo-300"
      />
      <div className="flex items-center justify-between">
        <span className="truncate text-sm font-semibold">{data.label}</span>
        <span
          className={cn("size-2 shrink-0 rounded-full", statusDot[data.status] ?? "bg-zinc-400")}
        />
      </div>
      <div className="mt-1.5 flex items-center gap-1.5">
        <KindBadge kind={data.kind} />
        {data.meta && (
          <span className="truncate font-mono text-[10px] text-muted-foreground">{data.meta}</span>
        )}
      </div>
    </div>
  );
}

// LayerGroupNode renders a tinted card behind each OSI band; children
// carry parentId + extent:"parent" so they stay contained.
function LayerGroupNode({ data }: NodeProps<GNode>) {
  const tone = layerTone[data.layer];
  return (
    <div
      className={cn(
        "h-full w-full cursor-pointer rounded-2xl border-2 px-3 py-2.5",
        tone.card,
        data.drilled ? "border-solid" : "border-dashed hover:border-solid",
      )}
    >
      <div className="flex items-center gap-2">
        <span className={cn("size-2 rounded-full", tone.dot)} />
        <span
          className={cn("font-mono text-[10px] font-medium uppercase tracking-widest", tone.text)}
        >
          {data.label}
        </span>
        <span className="ml-auto font-mono text-[10px] text-muted-foreground">{data.count}</span>
      </div>
    </div>
  );
}

const nodeTypes = { resource: ResourceNode, layerGroup: LayerGroupNode };
const elk = new ELK();

// layout runs ELK's layered algorithm with a compound container for each
// connected group within an OSI layer (INCLUDE_CHILDREN keeps cross-group edges routable). Child
// positions come back parent-relative — mapped straight onto React
// Flow's parentId/extent:"parent" model.
async function layout(
  nodes: RNode[],
  edges: Edge[],
  kindLayer: Map<string, OSILayer>,
): Promise<{ nodes: Node[]; edges: Edge[] }> {
  const layers = new Map(nodes.map((n) => [n.id, kindLayer.get(n.data.kind) ?? "infra"]));
  const groups = flowGroups(layers, edges).map(({ layer, members }, i) => ({
    id: `group-${i}`,
    layer,
    members,
  }));
  const groupLayers = new Map(groups.map((group) => [group.id, group.layer]));

  // Separate attachment points allow ELK to route parallel edges independently.
  const ports = new Map<string, NonNullable<ElkNode["ports"]>>();
  for (const edge of edges) {
    const outgoing = ports.get(edge.source) ?? [];
    outgoing.push({
      id: `${edge.id}:out`,
      width: 0,
      height: 0,
      layoutOptions: { "elk.port.side": "EAST" },
    });
    ports.set(edge.source, outgoing);
    const incoming = ports.get(edge.target) ?? [];
    incoming.push({
      id: `${edge.id}:in`,
      width: 0,
      height: 0,
      layoutOptions: { "elk.port.side": "WEST" },
    });
    ports.set(edge.target, incoming);
  }

  const resourceNode = (id: string): ElkNode => ({
    id,
    width: NODE_WIDTH,
    height: NODE_HEIGHT,
    layoutOptions: { "elk.portConstraints": "FIXED_SIDE" },
    ports: ports.get(id) ?? [],
  });
  const PAD = "[top=44,left=24,bottom=24,right=24]";
  const graph: ElkNode = {
    id: "root",
    layoutOptions: {
      "elk.algorithm": "layered",
      "elk.direction": "RIGHT",
      "elk.edgeRouting": "ORTHOGONAL",
      "elk.layered.spacing.nodeNodeBetweenLayers": "90",
      "elk.spacing.nodeNode": "36",
      "elk.spacing.edgeNode": "28",
      "elk.spacing.edgeEdge": "22",
      "elk.layered.spacing.edgeNodeBetweenLayers": "28",
      "elk.layered.spacing.edgeEdgeBetweenLayers": "22",
      "elk.layered.mergeEdges": "false",
      "elk.layered.mergeHierarchyEdges": "false",
      "elk.json.edgeCoords": "ROOT",
      "elk.hierarchyHandling": "INCLUDE_CHILDREN",
    },
    children: groups.map((group) =>
      group.members.length === 1
        ? resourceNode(group.members[0])
        : {
            id: group.id,
            layoutOptions: { "elk.padding": PAD },
            children: group.members.map(resourceNode),
          },
    ),
    edges: edges.map((e) => ({
      id: e.id,
      sources: [`${e.id}:out`],
      targets: [`${e.id}:in`],
      labels: [{ text: String(e.label), width: String(e.label).length * 7 + 12, height: 20 }],
    })),
  };
  const result = await elk.layout(graph);

  const byId = new Map(nodes.map((n) => [n.id, n]));
  const out: Node[] = [];
  const absolutePositions = new Map<string, Point>();
  for (const g of result.children ?? []) {
    const standalone = byId.get(g.id);
    if (standalone) {
      standalone.position = { x: g.x ?? 0, y: g.y ?? 0 };
      standalone.data.tone = layerTone[layers.get(g.id) ?? "infra"].stripe;
      absolutePositions.set(g.id, standalone.position);
      out.push(standalone);
      continue;
    }
    const layer = groupLayers.get(g.id) ?? "infra";
    const items = g.children ?? [];
    out.push({
      id: g.id,
      type: "layerGroup",
      position: { x: g.x ?? 0, y: g.y ?? 0 },
      data: { label: LAYER_TITLES[layer] ?? layer, count: items.length, layer, drilled: false },
      style: { width: g.width ?? 0, height: g.height ?? 0 },
      draggable: false,
      selectable: false,
    });
    for (const c of items) {
      const n = byId.get(c.id);
      if (!n) continue;
      n.parentId = g.id;
      n.extent = "parent";
      n.data.tone = layerTone[layer].stripe;
      n.position = { x: c.x ?? 0, y: c.y ?? 0 };
      absolutePositions.set(n.id, { x: (g.x ?? 0) + n.position.x, y: (g.y ?? 0) + n.position.y });
      out.push(n);
    }
  }
  const routes = new Map((result.edges ?? []).map((edge) => [edge.id, edge]));
  const routedEdges = edges.map((edge) => {
    const route = routes.get(edge.id);
    const section = route?.sections?.[0];
    const label = route?.labels?.[0];
    if (!section || !label) return edge;
    const source = absolutePositions.get(edge.source);
    const target = absolutePositions.get(edge.target);
    if (!source || !target) return edge;
    return {
      ...edge,
      data: {
        points: [section.startPoint, ...(section.bendPoints ?? []), section.endPoint],
        labelPosition: {
          x: (label.x ?? 0) + (label.width ?? 0) / 2,
          y: (label.y ?? 0) + (label.height ?? 0) / 2,
        },
        sourceOffset: {
          x: section.startPoint.x - source.x - NODE_WIDTH,
          y: section.startPoint.y - source.y - NODE_HEIGHT / 2,
        },
        targetOffset: {
          x: section.endPoint.x - target.x,
          y: section.endPoint.y - target.y - NODE_HEIGHT / 2,
        },
      },
    };
  });
  return { nodes: out, edges: routedEdges };
}

const LAYER_ORDER: OSILayer[] = ["L7", "L4", "L3", "infra"];
const LAYER_TITLES: Record<OSILayer, string> = {
  L7: "L7 · application",
  L4: "L4 · transport",
  L3: "L3 · network",
  infra: "infra · physical/org",
};

// layerLayout groups nodes into per-layer parent cards (L7 top → infra
// bottom) in a deterministic name-sorted grid — edges still render
// across cards. All cards share the widest band's width so they align.
// `drill` focuses a single band with a wider grid.
function layerLayout(
  nodes: RNode[],
  edges: Edge[],
  kindLayer: Map<string, OSILayer>,
  visible: Set<OSILayer>,
  drill: OSILayer | null,
): { nodes: Node[]; edges: Edge[] } {
  const bandOf = (n: RNode) => kindLayer.get(n.data.kind) ?? "infra";
  const kept = nodes.filter((n) => visible.has(bandOf(n)));
  const keptIds = new Set(kept.filter((n) => !drill || bandOf(n) === drill).map((n) => n.id));

  const W = NODE_WIDTH,
    H = NODE_HEIGHT,
    GAP_X = 80,
    GAP_Y = 36,
    COLS = drill ? 6 : 4,
    PAD_X = 20,
    PAD_TOP = 44,
    PAD_B = 20,
    BAND_GAP = 28;

  const bands = LAYER_ORDER.filter((l) => visible.has(l) && (!drill || l === drill))
    .map((layer) => ({
      layer,
      items: kept
        .filter((n) => bandOf(n) === layer)
        .toSorted((a, b) => a.data.label.localeCompare(b.data.label)),
    }))
    .filter((b) => b.items.length > 0 || b.layer === drill);

  const innerW = Math.max(
    ...bands.map((b) => {
      const cols = Math.min(b.items.length, COLS);
      return cols * W + (cols - 1) * GAP_X;
    }),
    W,
  );

  const out: Node[] = [];
  let y = 0;
  for (const { layer, items } of bands) {
    const rows = Math.ceil(items.length / COLS);
    const gh = PAD_TOP + rows * H + (rows - 1) * GAP_Y + PAD_B;
    const gid = `band-${layer}`;
    out.push({
      id: gid,
      type: "layerGroup",
      position: { x: 0, y },
      data: { label: LAYER_TITLES[layer], count: items.length, layer, drilled: drill === layer },
      style: { width: PAD_X * 2 + innerW, height: gh },
      draggable: false,
      selectable: false,
    });
    items.forEach((n, i) => {
      n.parentId = gid;
      n.extent = "parent";
      n.data.tone = layerTone[layer].stripe;
      n.position = {
        x: PAD_X + (i % COLS) * (W + GAP_X),
        y: PAD_TOP + Math.floor(i / COLS) * (H + GAP_Y),
      };
      out.push(n);
    });
    y += gh + BAND_GAP;
  }
  return {
    nodes: out,
    edges: edges.filter((e) => keptIds.has(e.source) && keptIds.has(e.target)),
  };
}

// Follow both directions independently so unrelated sibling branches stay dimmed.
function connectedPath(selected: string | null, nodes: Node[], edges: Edge[]) {
  const visibleIds = new Set(
    nodes.filter((node) => node.type === "resource").map((node) => node.id),
  );
  const nodeIds = new Set<string>();
  const edgeIds = new Set<string>();
  if (!selected || !visibleIds.has(selected)) return { nodeIds, edgeIds };

  for (const direction of ["incoming", "outgoing"] as const) {
    const linksByNode = new Map<string, Edge[]>();
    for (const edge of edges) {
      if (!visibleIds.has(edge.source) || !visibleIds.has(edge.target)) continue;
      const id = direction === "incoming" ? edge.target : edge.source;
      const links = linksByNode.get(id) ?? [];
      links.push(edge);
      linksByNode.set(id, links);
    }

    const pending = [selected];
    const visited = new Set([selected]);
    nodeIds.add(selected);
    while (pending.length) {
      const id = pending.pop()!;
      for (const edge of linksByNode.get(id) ?? []) {
        edgeIds.add(edge.id);
        const other = direction === "incoming" ? edge.source : edge.target;
        nodeIds.add(other);
        if (visited.has(other)) continue;
        visited.add(other);
        pending.push(other);
      }
    }
  }
  return { nodeIds, edgeIds };
}

const edgeSwatch: Record<string, string> = {
  depends_on: "bg-indigo-500",
  backed_up_by: "bg-emerald-500",
};

export function TopologyPage() {
  const navigate = useNavigate();
  const search = useSearch({ from: "/app/topology" });
  const edgeKind = search.kinds ?? "";
  const depth = search.depth ?? 3;
  const root = search.root ?? "";
  const view = search.view ?? "flow";
  const drill = search.drill ?? null;
  const visible = useMemo(() => new Set<OSILayer>(search.layers ?? OSI_LAYERS), [search.layers]);

  const update = (patch: Partial<typeof search>) => {
    navigate({ to: "/topology", search: { ...search, ...patch }, replace: true });
  };
  const setDrill = (l: OSILayer | null) => update({ drill: l ?? undefined });

  const { data: relKinds } = useQuery({
    queryKey: ["relationship-kinds"],
    queryFn: async () => (await api.get<{ data: Kind[] }>("/relationship-kinds")).data,
  });

  const { data: resKinds } = useQuery({
    queryKey: ["resource-kinds"],
    queryFn: async () => (await api.get<{ data: Kind[] }>("/resource-kinds")).data,
  });

  const kindLayer = useMemo(() => {
    const m = new Map<string, OSILayer>();
    for (const k of resKinds ?? []) m.set(k.name, k.osi_layer ?? "infra");
    return m;
  }, [resKinds]);

  const { data: resources } = useQuery({
    queryKey: ["resources-all"],
    queryFn: async () => (await api.get<Page<Resource>>("/resources" + qs({ limit: 500 }))).data,
  });

  const { data, isLoading } = useQuery({
    queryKey: ["topology", edgeKind, depth, root],
    queryFn: async () =>
      (
        await api.get<{ data: TopologyResult }>(
          "/topology" +
            qs({ kinds: edgeKind || undefined, root: root || undefined, depth, limit: 500 }),
        )
      ).data,
  });

  const toggleLayer = (l: OSILayer) => {
    const next = new Set(visible);
    if (next.has(l)) next.delete(l);
    else next.add(l);
    update({
      layers: next.size === OSI_LAYERS.length ? undefined : [...next],
      ...(drill === l ? { drill: undefined } : {}),
    });
  };

  const legendKinds = useMemo(
    () => [...new Set((data?.edges ?? []).map((e) => e.kind))].toSorted(),
    [data],
  );

  return (
    <div className="relative h-[calc(100dvh-3.5rem)] md:h-dvh">
      {isLoading ? (
        <Skeleton className="absolute inset-4" />
      ) : (
        <ReactFlowProvider initialMinZoom={MIN_ZOOM}>
          <FlowCanvas
            topology={data ?? { nodes: [], edges: [], truncated: false, depth }}
            view={view}
            kindLayer={kindLayer}
            visible={visible}
            drill={drill}
            onDrill={setDrill}
            onSelectNode={(id) => update({ sel: id ?? undefined })}
          />
        </ReactFlowProvider>
      )}

      {/* Floating top toolbar */}
      <div className="pointer-events-none absolute inset-x-4 top-4 z-10 flex flex-wrap items-start justify-between gap-3">
        <div className="pointer-events-auto flex max-w-full flex-wrap items-center gap-3 rounded-xl border border-border bg-card/90 px-4 py-2 shadow-lg backdrop-blur-md">
          <div>
            <h1 className="text-sm font-semibold">Topology</h1>
            <p className="font-mono text-[11px] text-muted-foreground">
              {(data?.nodes ?? []).length} nodes · {(data?.edges ?? []).length} edges
              {data?.truncated ? " · truncated" : ""}
            </p>
          </div>
          <div className="hidden h-6 w-px bg-border sm:block" />
          <div className="grid grid-cols-2 rounded-lg border border-border bg-muted/80 p-0.5 text-xs font-medium">
            {(["flow", "layers"] as const).map((v) => (
              <button
                key={v}
                onClick={() => update({ view: v, drill: undefined })}
                className={cn(
                  "rounded-md px-2.5 py-1 whitespace-nowrap transition",
                  view === v ? "bg-card shadow-sm" : "text-muted-foreground hover:text-foreground",
                )}
              >
                {v === "flow" ? "Flow" : "OSI layers"}
              </button>
            ))}
          </div>
          <SearchableSelect
            value={root || "__all__"}
            onValueChange={(v) => update({ root: v === "__all__" ? undefined : v })}
            options={[
              { value: "__all__", label: "Full graph" },
              ...(resources ?? []).map((r) => ({ value: r.id, label: r.name })),
            ]}
            placeholder="Focus root"
            searchPlaceholder="Search resources…"
            className="w-44"
          />
          <SearchableSelect
            value={edgeKind || "__all__"}
            onValueChange={(v) => update({ kinds: v === "__all__" ? undefined : v })}
            options={[
              { value: "__all__", label: "All edge kinds" },
              ...(relKinds ?? []).map((k) => ({ value: k.name, label: k.name })),
            ]}
            placeholder="Edge kind"
            searchPlaceholder="Search edge kinds…"
            className="w-36"
          />
          {root && (
            <SearchableSelect
              value={String(depth)}
              onValueChange={(v) => update({ depth: Number(v) })}
              options={[1, 2, 3, 4, 5].map((d) => ({ value: String(d), label: `depth ${d}` }))}
              searchPlaceholder="Depth…"
              className="w-28 font-mono"
            />
          )}
          {view === "layers" && (
            <div className="flex items-center gap-1.5">
              {LAYER_ORDER.map((l) => (
                <Badge
                  key={l}
                  variant={visible.has(l) ? "default" : "outline"}
                  className="cursor-pointer font-mono text-[10px] select-none"
                  onClick={() => toggleLayer(l)}
                >
                  {l}
                </Badge>
              ))}
            </div>
          )}
        </div>

        <div className="pointer-events-auto hidden flex-col gap-2 rounded-xl border border-border bg-card/90 px-3 py-2 font-mono text-[11px] text-muted-foreground shadow-lg backdrop-blur-md sm:flex">
          {view === "flow" && (
            <div className="flex flex-wrap items-center gap-3">
              {OSI_LAYERS.map((layer) => (
                <span
                  key={layer}
                  className={cn("flex items-center gap-1.5", layerTone[layer].text)}
                >
                  <span className={cn("size-2 rounded-full", layerTone[layer].dot)} />
                  {LAYER_TITLES[layer]}
                </span>
              ))}
            </div>
          )}
          <div className="flex flex-wrap items-center gap-2">
            {legendKinds.map((k) => (
              <span key={k} className="flex items-center gap-1.5">
                <span className={cn("h-0.5 w-4", edgeSwatch[k] ?? "bg-zinc-400")} />
                {k}
              </span>
            ))}
            {legendKinds.length === 0 && <span>no edges</span>}
          </div>
        </div>
      </div>
    </div>
  );
}

function FlowCanvas({
  topology,
  view,
  kindLayer,
  visible,
  drill,
  onDrill,
  onSelectNode,
}: {
  topology: TopologyResult;
  view: "flow" | "layers";
  kindLayer: Map<string, OSILayer>;
  visible: Set<OSILayer>;
  drill: OSILayer | null;
  onDrill: (l: OSILayer | null) => void;
  onSelectNode: (id: string | null) => void;
}) {
  const { data: me } = useMe();
  const canWrite = me?.user?.role === "admin" || me?.user?.role === "editor";
  const [relationship, setRelationship] = useState<{ source: Resource; target?: Resource } | null>(
    null,
  );
  const onConnect = useCallback(
    (connection: Connection) => {
      if (!canWrite || connection.source === connection.target) return;
      const source = topology.nodes?.find((node) => node.id === connection.source);
      const target = topology.nodes?.find((node) => node.id === connection.target);
      if (source && target) setRelationship({ source, target });
    },
    [canWrite, topology.nodes],
  );

  const onConnectEnd: OnConnectEnd = useCallback(
    (event, connection) => {
      if (!canWrite || connection.isValid || !connection.fromHandle) return;
      const point = "changedTouches" in event ? event.changedTouches[0] : event;
      if (!point) return;
      const targetId = document
        .elementFromPoint(point.clientX, point.clientY)
        ?.closest(".react-flow__node-resource")
        ?.getAttribute("data-id");
      if (!targetId) return;
      const fromId = connection.fromHandle.nodeId;
      const outgoing = connection.fromHandle.type === "source";
      onConnect({
        source: outgoing ? fromId : targetId,
        target: outgoing ? targetId : fromId,
        sourceHandle: null,
        targetHandle: null,
      });
    },
    [canWrite, onConnect],
  );

  const [nodes, setNodes, onNodesChange] = useNodesState<Node>([]);
  const [edges, setEdges, onEdgesChange] = useEdgesState<Edge>([]);

  // Selection is URL-driven (?sel=): node clicks write the param.
  const selParam = useSearch({ from: "/app/topology", select: (s) => s.sel });
  const selected = selParam ?? null;
  const initialFitView = useRef(!selParam).current;
  const rf = useReactFlow();
  const focusNode = useCallback(
    (id: string) => {
      return rf.fitView({
        nodes: [{ id }],
        padding: { top: "15%", bottom: "10%", left: "8%", right: "35%" },
        duration: 400,
        maxZoom: 1.5,
      });
    },
    [rf],
  );

  // Reflect ?sel= onto node.selected without touching layout.
  useEffect(() => {
    setNodes((ns) =>
      ns.every((n) => Boolean(n.selected) === (n.id === selParam))
        ? ns
        : ns.map((n) => ({ ...n, selected: n.id === selParam })),
    );
  }, [nodes, selParam, setNodes]);

  // Wait for the requested graph layout and actual node measurements before
  // moving the camera. A palette navigation can also request the same node again.
  const nodesInitialized = useNodesInitialized();
  const focusRequest = useLocation({ select: (location) => location.state.topologyFocus });
  const appliedTopology = useRef<TopologyResult | null>(null);
  const focusedFor = useRef<string | null>(null);
  useEffect(() => {
    if (!selParam) {
      focusedFor.current = null;
      return;
    }
    const key = `${selParam}:${focusRequest ?? ""}`;
    if (
      focusedFor.current === key ||
      appliedTopology.current !== topology ||
      !nodesInitialized ||
      !rf.viewportInitialized ||
      !nodes.some((n) => n.id === selParam)
    )
      return;

    focusedFor.current = key;
    void focusNode(selParam).then((fitted) => {
      if (!fitted && focusedFor.current === key) focusedFor.current = null;
    });
  }, [
    selParam,
    focusRequest,
    topology,
    nodesInitialized,
    rf.viewportInitialized,
    nodes,
    focusNode,
  ]);

  const path = useMemo(() => connectedPath(selected, nodes, edges), [selected, nodes, edges]);
  const displayNodes = useMemo(() => {
    if (!path.nodeIds.size) return nodes;
    const activeGroups = new Set(
      nodes.filter((node) => path.nodeIds.has(node.id)).map((node) => node.parentId),
    );
    return nodes.map((node) => {
      const highlighted = path.nodeIds.has(node.id);
      const active = highlighted || activeGroups.has(node.id);
      return {
        ...node,
        data: { ...node.data, highlighted },
        style: {
          ...node.style,
          opacity: active ? 1 : 0.18,
          transition: "opacity 180ms ease",
        },
      };
    });
  }, [nodes, path]);
  const displayEdges = useMemo(() => {
    if (!path.nodeIds.size) return edges;
    return edges.map((edge) => {
      const highlighted = path.edgeIds.has(edge.id);
      const opacity = highlighted ? 1 : 0.12;
      return {
        ...edge,
        animated: false,
        zIndex: highlighted ? 2 : edge.zIndex,
        style: {
          ...edge.style,
          opacity,
          ...(highlighted && { stroke: "#818cf8", strokeWidth: 2.5 }),
        },
        labelStyle: { ...edge.labelStyle, opacity },
        labelBgStyle: { ...edge.labelBgStyle, opacity },
      };
    });
  }, [edges, path]);

  useEffect(() => {
    let alive = true;
    const ns: RNode[] = (topology.nodes ?? []).map((n) => ({
      id: n.id,
      type: "resource",
      zIndex: 3,
      position: { x: 0, y: 0 },
      data: { label: n.name, kind: n.kind, status: n.status, meta: n.environment },
    }));
    const ids = new Set(ns.map((n) => n.id));
    const es: Edge[] = (topology.edges ?? [])
      .filter((e) => ids.has(e.source_id) && ids.has(e.target_id))
      .map((e) => ({
        id: e.id || `${e.source_id}->${e.target_id}:${e.kind}`,
        source: e.source_id,
        target: e.target_id,
        type: "topology",
        zIndex: 1,
        label: e.kind,
        markerEnd: { type: MarkerType.ArrowClosed, width: 14, height: 14 },
        labelStyle: {
          fontSize: 10,
          fontFamily: "JetBrains Mono, monospace",
          fill: "var(--muted-foreground)",
        },
        labelBgStyle: { fill: "var(--card)" },
        labelBgPadding: [4, 3],
        labelBgBorderRadius: 4,
        animated: e.kind === "depends_on",
        style:
          e.kind === "depends_on"
            ? { stroke: "#6366f1", strokeWidth: 2 }
            : e.kind === "backed_up_by"
              ? { stroke: "#10b981" }
              : { stroke: "var(--muted-foreground)", strokeWidth: 1.5 },
      }));
    const apply = (g: { nodes: Node[]; edges: Edge[] }) => {
      if (!alive) return;
      appliedTopology.current = topology;
      setNodes(g.nodes);
      setEdges(g.edges);
    };
    if (view === "layers") {
      apply(layerLayout(ns, es, kindLayer, visible, drill));
    } else {
      layout(ns, es, kindLayer).then(apply);
    }
    return () => {
      alive = false;
    };
  }, [topology, view, kindLayer, visible, drill, setNodes, setEdges]);

  const onNodeClick = useCallback(
    (_: unknown, node: Node) => {
      if (node.type === "resource") {
        if (node.id === selected) void focusNode(node.id);
        onSelectNode(node.id);
      } else if (
        view === "layers" &&
        node.type === "layerGroup" &&
        node.data.layer &&
        !node.data.drilled
      ) {
        onDrill(node.data.layer as OSILayer);
      }
    },
    [focusNode, onDrill, onSelectNode, selected, view],
  );

  // Populated bands drive the drill breadcrumb's prev/next targets.
  const populated = useMemo(() => {
    const counts = new Map<OSILayer, number>();
    for (const n of topology.nodes ?? []) {
      const l = kindLayer.get(n.kind) ?? ("infra" as OSILayer);
      counts.set(l, (counts.get(l) ?? 0) + 1);
    }
    return LAYER_ORDER.filter((l) => visible.has(l) && (counts.get(l) ?? 0) > 0);
  }, [topology, kindLayer, visible]);
  const drillIdx = drill ? populated.indexOf(drill) : -1;
  const prevLayer = drillIdx > 0 ? populated[drillIdx - 1] : null;
  const nextLayer =
    drillIdx >= 0 && drillIdx < populated.length - 1 ? populated[drillIdx + 1] : null;

  const selectedNode = useMemo(
    () => (topology.nodes ?? []).find((n) => n.id === selected),
    [topology, selected],
  );

  const {
    data: neighbors,
    isPending: neighborsLoading,
    isError: neighborsError,
  } = useQuery({
    queryKey: ["neighbors", selected],
    queryFn: async () =>
      (await api.get<{ data: NeighborResult }>(`/resources/${selected}/neighbors`)).data,
    enabled: Boolean(selectedNode),
  });
  const connections = neighbors?.edges ?? [];
  const neighborResources = new Map((neighbors?.nodes ?? []).map((node) => [node.id, node]));
  if (selectedNode) neighborResources.set(selectedNode.id, selectedNode);
  const visibleNodeIds = new Set(nodes.map((node) => node.id));

  return (
    <div className="relative h-full w-full">
      <ReactFlow
        nodes={displayNodes}
        edges={displayEdges}
        nodeTypes={nodeTypes}
        edgeTypes={edgeTypes}
        onNodesChange={onNodesChange}
        onEdgesChange={onEdgesChange}
        nodesConnectable={canWrite}
        isValidConnection={(connection) => connection.source !== connection.target}
        onConnect={onConnect}
        onConnectEnd={onConnectEnd}
        onNodeClick={onNodeClick}
        onPaneClick={() => onSelectNode(null)}
        minZoom={MIN_ZOOM}
        fitView={initialFitView}
        fitViewOptions={{ minZoom: MIN_ZOOM }}
        proOptions={{ hideAttribution: true }}
      >
        <Background variant={BackgroundVariant.Dots} gap={24} />
        {!selectedNode && (
          <MiniMap pannable zoomable position="bottom-right" className="!rounded-xl !bg-card" />
        )}
        <Controls position="bottom-left" />
      </ReactFlow>

      {canWrite && relationship && (
        <AddRelationshipDialog
          resource={relationship.source}
          presetOther={relationship.target}
          open
          showTrigger={false}
          onOpenChange={(open) => {
            if (!open) setRelationship(null);
          }}
        />
      )}

      {/* Drill breadcrumb — shown while focused on one OSI band */}
      {view === "layers" && drill && (
        <div className="absolute top-24 left-4 z-10 flex items-center gap-2 rounded-xl border border-border bg-card/90 px-3 py-1.5 font-mono text-[11px] shadow-lg backdrop-blur-md">
          <button
            className="flex items-center gap-1.5 text-muted-foreground transition hover:text-foreground"
            onClick={() => onDrill(null)}
          >
            <HugeiconsIcon icon={Layers01Icon} strokeWidth={2} className="size-3" />
            layers
          </button>
          <span className="text-muted-foreground/50">›</span>
          <span className={layerTone[drill].text}>{LAYER_TITLES[drill]}</span>
          {(prevLayer || nextLayer) && <div className="ml-1 h-4 w-px bg-border" />}
          {prevLayer && (
            <button
              className={cn(
                "flex items-center gap-0.5 transition hover:opacity-100",
                layerTone[prevLayer].text,
                "opacity-70",
              )}
              onClick={() => onDrill(prevLayer)}
            >
              <HugeiconsIcon icon={ArrowUp01Icon} strokeWidth={2} className="size-3" />
              {prevLayer}
            </button>
          )}
          {nextLayer && (
            <button
              className={cn(
                "flex items-center gap-0.5 transition hover:opacity-100",
                layerTone[nextLayer].text,
                "opacity-70",
              )}
              onClick={() => onDrill(nextLayer)}
            >
              <HugeiconsIcon icon={ArrowDown01Icon} strokeWidth={2} className="size-3" />
              {nextLayer}
            </button>
          )}
        </div>
      )}

      {/* Floating inspector */}
      {selectedNode && (
        <div className="absolute top-24 right-4 bottom-4 z-10 flex w-72 flex-col overflow-hidden rounded-2xl border border-border bg-card p-5 shadow-2xl backdrop-blur-md">
          <div className="flex min-h-0 flex-1 flex-col gap-4">
            <div className="flex shrink-0 items-start justify-between gap-2">
              <div className="min-w-0">
                <div className="font-mono text-[10px] uppercase tracking-wider text-muted-foreground">
                  Selected node
                </div>
                <h2 className="mt-0.5 truncate text-base font-semibold">{selectedNode.name}</h2>
              </div>
              <StatusBadge status={selectedNode.status} />
            </div>
            <div className="flex shrink-0 flex-wrap gap-1.5">
              <KindBadge kind={selectedNode.kind} />
              {selectedNode.environment && (
                <Badge variant="secondary" className="font-mono text-xs font-normal">
                  {selectedNode.environment}
                </Badge>
              )}
              {kindLayer.get(selectedNode.kind) && (
                <Badge variant="secondary" className="font-mono text-[10px] font-normal">
                  {kindLayer.get(selectedNode.kind)}
                </Badge>
              )}
            </div>
            <div className="shrink-0 space-y-2 border-t border-border pt-3 text-xs">
              <div className="flex justify-between">
                <span className="text-muted-foreground">Owner</span>
                <span className="font-medium">{selectedNode.owner || "—"}</span>
              </div>
              <div className="flex justify-between">
                <span className="text-muted-foreground">Connections</span>
                <span className="font-mono">
                  {neighbors ? `${connections.length}${neighbors.truncated ? "+" : ""} edges` : "—"}
                </span>
              </div>
              <div className="flex justify-between">
                <span className="text-muted-foreground">Criticality</span>
                <span
                  className={cn(
                    "font-mono",
                    selectedNode.criticality === "high" && "text-amber-500",
                  )}
                >
                  {selectedNode.criticality || "—"}
                </span>
              </div>
            </div>
            <section className="flex min-h-0 flex-1 flex-col gap-2 border-t border-border pt-3">
              <div className="flex shrink-0 items-center justify-between gap-2">
                <h3 className="text-xs font-semibold">Direct connections</h3>
                {canWrite && (
                  <Button
                    size="sm"
                    variant="outline"
                    onClick={() => setRelationship({ source: selectedNode })}
                  >
                    <HugeiconsIcon icon={Add01Icon} strokeWidth={2} className="size-3.5" /> Add
                  </Button>
                )}
              </div>
              {neighborsLoading && <Skeleton className="h-12 w-full" />}
              {neighborsError && (
                <p className="text-xs text-muted-foreground">Could not load connections.</p>
              )}
              {neighbors && connections.length === 0 && (
                <p className="text-xs text-muted-foreground">No direct connections.</p>
              )}
              <ul
                key={selectedNode.id}
                className="min-h-0 flex-1 space-y-1.5 overflow-y-auto overscroll-contain pr-1"
              >
                {connections.map((edge) => {
                  const outgoing = edge.source_id === selectedNode.id;
                  const otherId = outgoing ? edge.target_id : edge.source_id;
                  const other = neighborResources.get(otherId);
                  const name = other?.name ?? otherId;
                  const inView = visibleNodeIds.has(otherId);
                  const cardClass =
                    "block w-full cursor-pointer space-y-1.5 rounded-lg border border-border bg-muted/30 px-2.5 py-2 text-left transition-colors hover:border-indigo-500/60 hover:bg-muted/70 focus-visible:outline-none focus-visible:border-indigo-500";
                  const content = (
                    <>
                      <span className="flex items-center justify-between gap-2">
                        <span className="min-w-0 truncate text-xs font-medium">{name}</span>
                        {other && <KindBadge kind={other.kind} />}
                      </span>
                      <span className="flex flex-wrap items-center gap-1.5 font-mono text-[10px]">
                        <span className={outgoing ? "text-indigo-500" : "text-emerald-500"}>
                          {otherId === selectedNode.id
                            ? "Self"
                            : outgoing
                              ? "→ Outgoing"
                              : "← Incoming"}
                        </span>
                        <span className="text-muted-foreground">{edge.kind}</span>
                      </span>
                    </>
                  );
                  return (
                    <li key={edge.id}>
                      {inView ? (
                        <button
                          type="button"
                          className={cardClass}
                          title={name}
                          onClick={() => {
                            if (otherId === selected) void focusNode(otherId);
                            onSelectNode(otherId);
                          }}
                        >
                          {content}
                        </button>
                      ) : (
                        <Link
                          to="/resources/$id"
                          params={{ id: otherId }}
                          title={name}
                          className={cardClass}
                        >
                          {content}
                        </Link>
                      )}
                    </li>
                  );
                })}
              </ul>
              {neighbors?.truncated && (
                <p className="text-xs text-muted-foreground">
                  Showing the first {connections.length} connections.
                </p>
              )}
            </section>
          </div>
          <div className="mt-4 shrink-0 space-y-2">
            <Button variant="outline" size="sm" className="w-full" asChild>
              <Link to="/impact" search={{ resource: selectedNode.id }}>
                Analyze blast radius
              </Link>
            </Button>
            <Button size="sm" className="w-full" asChild>
              <Link to="/resources/$id" params={{ id: selectedNode.id }}>
                Open resource details →
              </Link>
            </Button>
          </div>
        </div>
      )}
    </div>
  );
}
