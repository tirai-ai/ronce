import { useCallback, useEffect, useRef, useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import {
  Background,
  BackgroundVariant,
  BaseEdge,
  Controls,
  EdgeLabelRenderer,
  Handle,
  MarkerType,
  MiniMap,
  Position,
  ReactFlow,
  getSmoothStepPath,
  useNodesState,
  useReactFlow,
  type Edge,
  type EdgeProps,
  type Node,
  type NodeProps,
} from "@xyflow/react";
import "@xyflow/react/dist/style.css";
import { useTheme } from "next-themes";
import { toast } from "sonner";
import { Badge } from "@/components/ui/badge";
import { api, ApiError } from "@/lib/api";
import {
  computeScratchpadLayout,
  type ScratchpadCanvasLayout,
  type ScratchpadPoint,
} from "@/lib/scratchpad-layout";
import {
  scratchpadToneClasses,
  textToneClass,
  toneOf,
  type Scratchpad,
  type ScratchpadAnnotation,
  type ScratchpadEdge,
  type ScratchpadLayoutResult,
  type ScratchpadNode,
  type ScratchpadPin,
  type ScratchpadZone,
} from "@/lib/scratchpad-types";
import { cn } from "@/lib/utils";

type ScratchNodeData = { node: ScratchpadNode; pinned: boolean };
type ScratchFlowNode = Node<ScratchNodeData, "scratchNode">;
type ZoneFlowNode = Node<{ zone: ScratchpadZone }, "scratchZone">;
type AnnotationFlowNode = Node<{ annotation: ScratchpadAnnotation }, "scratchAnnotation">;
type ScratchFlowEdge = Edge<{ edge: ScratchpadEdge; points?: ScratchpadPoint[] }, "scratchEdge">;

const edgeColors: Record<string, { light: string; dark: string }> = {
  neutral: { light: "#71717a", dark: "#a1a1aa" },
  cyan: { light: "#0891b2", dark: "#22d3ee" },
  emerald: { light: "#059669", dark: "#34d399" },
  purple: { light: "#9333ea", dark: "#c084fc" },
  amber: { light: "#d97706", dark: "#fbbf24" },
  rose: { light: "#e11d48", dark: "#fb7185" },
};

function orthogonalPath(points: ScratchpadPoint[]): string {
  return points.map((point, index) => `${index === 0 ? "M" : "L"} ${point.x} ${point.y}`).join(" ");
}

function polylineMidpoint(points: ScratchpadPoint[]): { x: number; y: number } {
  let total = 0;
  const lengths: number[] = [];
  for (let i = 1; i < points.length; i++) {
    const length = Math.hypot(points[i].x - points[i - 1].x, points[i].y - points[i - 1].y);
    lengths.push(length);
    total += length;
  }
  let remaining = total / 2;
  for (let i = 1; i < points.length; i++) {
    const length = lengths[i - 1];
    if (remaining > length && i < points.length - 1) {
      remaining -= length;
      continue;
    }
    const ratio = length === 0 ? 0 : remaining / length;
    return {
      x: points[i - 1].x + (points[i].x - points[i - 1].x) * ratio,
      y: points[i - 1].y + (points[i].y - points[i - 1].y) * ratio,
    };
  }
  return points[0] ?? { x: 0, y: 0 };
}

function ScratchpadEdgeView(props: EdgeProps<ScratchFlowEdge>) {
  const { resolvedTheme } = useTheme();
  const edge = props.data?.edge;
  const tone = toneOf(edge?.tone);
  const color = edgeColors[tone][resolvedTheme === "dark" ? "dark" : "light"];
  const routedPoints = props.data?.points;
  const [path, labelX, labelY] = routedPoints?.length
    ? [
        orthogonalPath(routedPoints),
        polylineMidpoint(routedPoints).x,
        polylineMidpoint(routedPoints).y,
      ]
    : getSmoothStepPath({
        sourceX: props.sourceX,
        sourceY: props.sourceY,
        sourcePosition: props.sourcePosition,
        targetX: props.targetX,
        targetY: props.targetY,
        targetPosition: props.targetPosition,
        borderRadius: 10,
      });
  return (
    <>
      <BaseEdge
        id={props.id}
        path={path}
        style={{
          stroke: color,
          strokeWidth: props.selected ? 2.5 : 1.7,
          strokeDasharray: edge?.dashed ? "7 5" : undefined,
          strokeLinejoin: "round",
          opacity: 0.92,
        }}
        markerEnd={props.markerEnd}
        markerStart={props.markerStart}
      />
      {(edge?.label || edge?.sublabel) && (
        <EdgeLabelRenderer>
          <div
            className="nodrag nopan pointer-events-none absolute rounded-md border border-border bg-background/95 px-1.5 py-0.5 text-center font-mono shadow-sm"
            style={{ transform: `translate(-50%, -50%) translate(${labelX}px,${labelY}px)` }}
          >
            {edge.label && (
              <div className="text-[9px] font-semibold" style={{ color }}>
                {edge.label}
              </div>
            )}
            {edge.sublabel && (
              <div className="text-[8px] text-muted-foreground">{edge.sublabel}</div>
            )}
          </div>
        </EdgeLabelRenderer>
      )}
    </>
  );
}

function ScratchpadNodeView({ data, selected, isConnectable }: NodeProps<ScratchFlowNode>) {
  const node = data.node;
  const tone = scratchpadToneClasses[toneOf(node.tone)];
  return (
    <div
      className={cn(
        "relative flex h-full w-full flex-col rounded-xl border bg-card px-3 py-2 text-left shadow-md transition-shadow",
        tone.card,
        selected && "ring-4 ring-indigo-500/20 border-indigo-500",
      )}
    >
      <Handle
        type="target"
        position={Position.Left}
        isConnectable={isConnectable}
        className="!size-1 !opacity-0"
      />
      <Handle
        type="source"
        position={Position.Right}
        isConnectable={isConnectable}
        className="!size-1 !opacity-0"
      />
      <div className="flex min-w-0 items-start justify-between gap-2">
        <div className="min-w-0">
          <div className="truncate text-[12px] font-semibold leading-5">{node.title}</div>
          {node.subtitle && (
            <div className="truncate font-mono text-[9px] leading-4 text-muted-foreground">
              {node.subtitle}
            </div>
          )}
        </div>
        <Badge
          variant="outline"
          className={cn(
            "h-4 shrink-0 border px-1 font-mono text-[8px] uppercase",
            tone.soft,
            tone.text,
          )}
        >
          {node.type}
        </Badge>
      </div>
      {(node.details?.length ?? 0) > 0 && (
        <div className="mt-1.5 space-y-0.5 border-t border-border/60 pt-1.5">
          {node.details!.map((line, i) => (
            <div
              key={i}
              className={cn("truncate font-mono text-[9px] leading-3.5", textToneClass(line.tone))}
              title={line.text}
            >
              {line.text}
            </div>
          ))}
        </div>
      )}
      {data.pinned && (
        <span
          title="pinned"
          className="absolute bottom-1.5 right-1.5 size-1.5 rounded-full bg-muted-foreground/60"
        />
      )}
    </div>
  );
}

function ScratchpadZoneView({ data }: NodeProps<ZoneFlowNode>) {
  const zone = data.zone;
  const tone = scratchpadToneClasses[toneOf(zone.tone ?? "amber")];
  return (
    <div
      className={cn(
        "pointer-events-none h-full w-full rounded-2xl border-2 bg-transparent",
        zone.style === "solid" ? "border-solid" : "border-dashed",
        tone.border,
      )}
    >
      <div className="flex items-center gap-2 px-3 pt-2">
        <span className={cn("size-2 rounded-full", tone.dot)} />
        <span
          className={cn(
            "truncate font-mono text-[10px] font-semibold uppercase tracking-widest",
            tone.text,
          )}
        >
          {zone.label}
        </span>
      </div>
      {zone.description && (
        <div className="truncate px-3 pt-0.5 font-mono text-[9px] text-muted-foreground">
          {zone.description}
        </div>
      )}
    </div>
  );
}

function ScratchpadAnnotationView({ data }: NodeProps<AnnotationFlowNode>) {
  const annotation = data.annotation;
  const toneName =
    annotation.tone ??
    (annotation.type === "warning" || annotation.type === "risk" ? "rose" : "amber");
  const tone = scratchpadToneClasses[toneOf(toneName)];
  return (
    <div
      className={cn(
        "h-full w-full rounded-xl border bg-card/95 px-3 py-2 shadow-md",
        tone.border,
        annotation.type === "warning" || annotation.type === "risk"
          ? "border-dashed"
          : "border-solid",
      )}
    >
      <div className="flex items-center gap-2">
        <span className={cn("size-1.5 rounded-full", tone.dot)} />
        <span
          className={cn("font-mono text-[9px] font-semibold uppercase tracking-widest", tone.text)}
        >
          {annotation.type}
        </span>
      </div>
      {annotation.title && (
        <div className="mt-1 text-[11px] font-semibold leading-4">{annotation.title}</div>
      )}
      <div className="mt-1 whitespace-pre-wrap font-mono text-[9px] leading-3.5 text-muted-foreground">
        {annotation.body}
      </div>
    </div>
  );
}

const nodeTypes = {
  scratchNode: ScratchpadNodeView,
  scratchZone: ScratchpadZoneView,
  scratchAnnotation: ScratchpadAnnotationView,
};
const edgeTypes = { scratchEdge: ScratchpadEdgeView };

type LayoutSaveInput = {
  pins: Record<string, ScratchpadPin>;
  replace: boolean;
};

function toFlow(
  layout: ScratchpadCanvasLayout,
  edges: ScratchpadEdge[],
  theme: "light" | "dark",
): {
  nodes: Node[];
  edges: Edge[];
} {
  const flowNodes: Node[] = [];
  for (const z of layout.zones) {
    flowNodes.push({
      id: `zone:${z.zone.id}`,
      type: "scratchZone",
      position: { x: z.x, y: z.y },
      data: { zone: z.zone },
      style: { width: z.width, height: z.height, zIndex: 0 },
      draggable: false,
      selectable: false,
      focusable: false,
    });
  }
  for (const a of layout.annotations) {
    flowNodes.push({
      id: `annotation:${a.annotation.id}`,
      type: "scratchAnnotation",
      position: { x: a.x, y: a.y },
      data: { annotation: a.annotation },
      style: { width: a.width, height: a.height, zIndex: 1 },
      draggable: false,
      selectable: false,
      focusable: false,
    });
  }
  for (const n of layout.nodes) {
    flowNodes.push({
      id: n.node.id,
      type: "scratchNode",
      position: { x: n.x, y: n.y },
      data: { node: n.node, pinned: n.pinned },
      style: { width: n.width, height: n.height, zIndex: 2 },
    });
  }
  const pinnedIds = new Set(layout.nodes.filter((n) => n.pinned).map((n) => n.node.id));
  return {
    nodes: flowNodes,
    edges: edges.map((edge) => {
      const marker = {
        type: MarkerType.ArrowClosed,
        width: 16,
        height: 16,
        color: edgeColors[toneOf(edge.tone)][theme],
      };
      return {
        id: edge.id,
        source: edge.source,
        target: edge.target,
        type: "scratchEdge",
        data: {
          edge,
          // ELK routes are authoritative only while both endpoints are in
          // their automatic positions. A human-pinned endpoint invalidates
          // the precomputed obstacle-aware route, so fall back to React
          // Flow's local smooth-step routing for that edge.
          points:
            pinnedIds.has(edge.source) || pinnedIds.has(edge.target)
              ? undefined
              : layout.edgeRoutes[edge.id],
        },
        markerEnd: marker,
        markerStart: edge.direction === "bidirectional" ? marker : undefined,
      };
    }),
  };
}

export function ScratchpadCanvas({
  scratchpad,
  canEdit,
  resetSignal,
}: {
  scratchpad: Scratchpad;
  canEdit: boolean;
  resetSignal: number;
}) {
  const document = scratchpad.document;
  const [nodes, setNodes, onNodesChange] = useNodesState<Node>([]);
  const [edges, setEdges] = useState<Edge[]>([]);
  const [layoutError, setLayoutError] = useState<string | null>(null);
  const nodesRef = useRef<Node[]>([]);
  const pinnedRef = useRef(new Set(Object.keys(document.layout?.pins ?? {})));
  const hasFitRef = useRef(false);
  const semanticKeyRef = useRef("");
  const saveTimer = useRef<number | undefined>(undefined);
  const qc = useQueryClient();
  const { fitView } = useReactFlow();
  const { resolvedTheme } = useTheme();
  const edgeTheme = resolvedTheme === "dark" ? "dark" : "light";

  const setPinned = useCallback((next: Set<string>) => {
    pinnedRef.current = next;
  }, []);

  // Reflect pin state in node cards imperatively. Doing this in an effect
  // that depends on the node array creates a React Flow update loop.
  const applyPinnedFlags = useCallback(
    (pinned: Set<string>) => {
      const nextNodes = nodesRef.current.map((node) =>
        node.type === "scratchNode"
          ? { ...node, data: { ...(node.data as ScratchNodeData), pinned: pinned.has(node.id) } }
          : node,
      );
      nodesRef.current = nextNodes;
      setNodes(nextNodes);
    },
    [setNodes],
  );

  const saveLayout = useMutation({
    mutationFn: async (input: LayoutSaveInput) => {
      // Queued autosaves can start before React has committed the previous
      // response. Read the freshest cached version at execution time rather
      // than closing over the version from an older render.
      const latestVersion =
        qc.getQueryData<Scratchpad>(["scratchpad", scratchpad.id])?.version ?? scratchpad.version;
      return (
        await api.patch<{ data: ScratchpadLayoutResult }>(`/scratchpads/${scratchpad.id}/layout`, {
          base_version: latestVersion,
          pins: input.pins,
          unpin: [],
          replace: input.replace,
        })
      ).data;
    },
    onSuccess: (result) => {
      qc.setQueryData(["scratchpad", scratchpad.id], (old: Scratchpad | undefined) =>
        !old || result.scratchpad.version >= old.version ? result.scratchpad : old,
      );
      qc.invalidateQueries({ queryKey: ["scratchpads"] });
      if (result.dropped_pins?.length) {
        toast.info(`dropped pins for removed nodes: ${result.dropped_pins.join(", ")}`);
      }
    },
    onError: (e) => {
      toast.error(e instanceof ApiError ? e.body.message : "layout autosave failed");
    },
  });

  const collectPins = useCallback((): Record<string, ScratchpadPin> => {
    const pins: Record<string, ScratchpadPin> = {};
    for (const id of pinnedRef.current) {
      const node = nodesRef.current.find((n) => n.id === id && n.type === "scratchNode");
      if (!node) continue;
      pins[id] = { x: Math.round(node.position.x), y: Math.round(node.position.y) };
    }
    return pins;
  }, []);

  // useMutation's result object is recreated each render. Keep only a ref to
  // it so scheduleSave remains stable; reset-pin effects must not re-fire
  // after every React Flow node render.
  const saveLayoutRef = useRef(saveLayout);
  useEffect(() => {
    saveLayoutRef.current = saveLayout;
  }, [saveLayout]);

  // Serialize autosaves. Dragging a second node while the previous PATCH is
  // still in flight must not allow an older complete pin snapshot to win by
  // reaching the server later. Mutation callbacks still own error reporting.
  const saveQueue = useRef<Promise<void>>(Promise.resolve());
  const enqueueSave = useCallback(
    (replace: boolean) => {
      const pins = collectPins();
      saveQueue.current = saveQueue.current.then(
        () =>
          new Promise<void>((resolve) => {
            saveLayoutRef.current.mutate({ pins, replace }, { onSettled: () => resolve() });
          }),
      );
    },
    [collectPins],
  );

  const scheduleSave = useCallback(
    (replace = false) => {
      if (!canEdit) return;
      window.clearTimeout(saveTimer.current);
      saveTimer.current = window.setTimeout(() => enqueueSave(replace), 800);
    },
    [canEdit, enqueueSave],
  );

  useEffect(() => () => window.clearTimeout(saveTimer.current), []);

  useEffect(() => {
    const valid = new Set(document.nodes.map((n) => n.id));
    setPinned(new Set([...pinnedRef.current].filter((id) => valid.has(id))));
  }, [document, setPinned]);

  useEffect(() => {
    let cancelled = false;
    setLayoutError(null);
    computeScratchpadLayout(document)
      .then((layout) => {
        if (cancelled) return;
        const flow = toFlow(layout, document.edges ?? [], edgeTheme);
        setNodes(flow.nodes);
        nodesRef.current = flow.nodes;
        setEdges(flow.edges);
        // Pin-only writes must not disturb the user's viewport. A semantic
        // agent update, however, can change the graph extent substantially
        // and deserves one refit. layout.pins is therefore stripped before
        // fingerprinting.
        const semanticKey = JSON.stringify({
          ...document,
          layout: { mode: document.layout?.mode ?? "auto" },
        });
        const semanticChanged = semanticKeyRef.current !== semanticKey;
        if (!hasFitRef.current || semanticChanged) {
          hasFitRef.current = true;
          semanticKeyRef.current = semanticKey;
          window.setTimeout(() => fitView({ padding: "8%", duration: 250 }), 60);
        }
      })
      .catch((e) => {
        if (!cancelled) setLayoutError(e instanceof Error ? e.message : "layout failed");
      });
    return () => {
      cancelled = true;
    };
  }, [document, fitView, setNodes, edgeTheme]);

  useEffect(() => {
    nodesRef.current = nodes;
  }, [nodes]);

  useEffect(() => {
    if (resetSignal === 0) return;
    const empty = new Set<string>();
    setPinned(empty);
    applyPinnedFlags(empty);
    scheduleSave(true);
  }, [resetSignal, setPinned, scheduleSave, applyPinnedFlags]);

  const onNodeDragStop = useCallback(
    (_event: unknown, node: Node) => {
      if (!canEdit || node.type !== "scratchNode") return;
      const next = new Set(pinnedRef.current);
      next.add(node.id);
      setPinned(next);
      nodesRef.current = nodesRef.current.map((n) => (n.id === node.id ? node : n));
      applyPinnedFlags(next);
      scheduleSave();
    },
    [canEdit, scheduleSave, setPinned, applyPinnedFlags],
  );

  if (layoutError) {
    return (
      <div className="flex h-full items-center justify-center text-sm text-destructive">
        Auto-layout failed: {layoutError}
      </div>
    );
  }

  return (
    <ReactFlow
      nodes={nodes}
      edges={edges}
      nodeTypes={nodeTypes}
      edgeTypes={edgeTypes}
      onNodesChange={onNodesChange}
      onNodeDragStop={onNodeDragStop}
      nodesDraggable={canEdit}
      nodesConnectable={false}
      elementsSelectable={true}
      minZoom={0.03}
      maxZoom={1.8}
      fitView
      fitViewOptions={{ padding: "8%" }}
      proOptions={{ hideAttribution: false }}
    >
      <Background variant={BackgroundVariant.Dots} gap={18} size={1} className="opacity-60" />
      <Controls showInteractive={false} className="scratchpad-canvas-ui" />
      <MiniMap
        pannable
        zoomable
        className="scratchpad-canvas-ui !bg-background/90"
        nodeColor={(node) =>
          node.type === "scratchZone" || node.type === "scratchAnnotation"
            ? "transparent"
            : "#6366f1"
        }
      />
    </ReactFlow>
  );
}
