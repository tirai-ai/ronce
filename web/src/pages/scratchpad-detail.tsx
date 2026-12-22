import { useRef, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useParams } from "@tanstack/react-router";
import {
  Archive01Icon,
  ArrowLeft01Icon,
  Download01Icon,
  Image01Icon,
  Refresh01Icon,
} from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import { toPng } from "html-to-image";
import { ReactFlowProvider, useReactFlow } from "@xyflow/react";
import { toast } from "sonner";
import { ScratchpadCanvas } from "@/components/scratchpad/flow";
import { ScratchpadLegend, ScratchpadPanels } from "@/components/scratchpad/poster-sections";
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
  AlertDialogTrigger,
} from "@/components/ui/alert-dialog";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { api, ApiError } from "@/lib/api";
import { can, useMe } from "@/lib/auth";
import type { Scratchpad } from "@/lib/scratchpad-types";

function slugify(s: string) {
  return (
    s
      .toLowerCase()
      .replace(/[^a-z0-9]+/g, "-")
      .replace(/^-+|-+$/g, "")
      .slice(0, 80) || "scratchpad"
  );
}

function download(filename: string, href: string) {
  const a = document.createElement("a");
  a.href = href;
  a.download = filename;
  document.body.appendChild(a);
  a.click();
  a.remove();
}

function formatDate(iso: string) {
  const d = new Date(iso);
  return Number.isNaN(d.getTime()) ? iso : d.toLocaleString();
}

function ScratchpadDetailInner({ id }: { id: string }) {
  const qc = useQueryClient();
  const { data: me } = useMe();
  const posterRef = useRef<HTMLDivElement>(null);
  const [resetSignal, setResetSignal] = useState(0);
  const [exporting, setExporting] = useState(false);
  const { fitView, getViewport, setViewport } = useReactFlow();

  const { data: scratchpad, isLoading } = useQuery({
    queryKey: ["scratchpad", id],
    queryFn: async () => (await api.get<{ data: Scratchpad }>(`/scratchpads/${id}`)).data,
  });

  const archive = useMutation({
    mutationFn: async (archived: boolean) =>
      (
        await api.post<{ data: Scratchpad }>(
          `/scratchpads/${id}/${archived ? "archive" : "unarchive"}`,
          {},
          scratchpad?.version ?? 0,
        )
      ).data,
    onSuccess: (sp) => {
      qc.setQueryData(["scratchpad", id], sp);
      qc.invalidateQueries({ queryKey: ["scratchpads"] });
      toast.success(sp.archived_at ? "scratchpad archived" : "scratchpad unarchived");
    },
    onError: (e) => toast.error(e instanceof ApiError ? e.body.message : "archive action failed"),
  });

  if (isLoading) {
    return (
      <div className="mx-auto max-w-[1500px] space-y-4 px-6 py-7">
        <Skeleton className="h-8 w-80" />
        <Skeleton className="h-[620px] w-full rounded-2xl" />
      </div>
    );
  }
  if (!scratchpad) {
    return (
      <div className="mx-auto max-w-3xl px-6 py-16 text-center">
        <h1 className="text-lg font-semibold">Scratchpad not found</h1>
        <Button asChild variant="outline" className="mt-4">
          <Link to="/scratchpads">Back to scratchpads</Link>
        </Button>
      </div>
    );
  }

  const doc = scratchpad.document;
  const canWrite = can(me, "scratchpad:write");
  const canEditLayout = canWrite && !scratchpad.archived_at;
  const baseName = slugify(doc.meta.title || scratchpad.title);

  const exportJSON = () => {
    const blob = new Blob([JSON.stringify(doc, null, 2) + "\n"], { type: "application/json" });
    const url = URL.createObjectURL(blob);
    download(`${baseName}.scratchpad.json`, url);
    window.setTimeout(() => URL.revokeObjectURL(url), 1000);
  };

  const exportPNG = async () => {
    if (!posterRef.current) return;
    setExporting(true);
    const viewport = getViewport();
    try {
      await fitView({ padding: "8%", duration: 0 });
      await document.fonts.ready;
      await new Promise((resolve) => requestAnimationFrame(() => requestAnimationFrame(resolve)));
      const dataUrl = await toPng(posterRef.current, {
        pixelRatio: 2,
        cacheBust: true,
        filter: (node) =>
          !(node instanceof HTMLElement && node.classList.contains("scratchpad-canvas-ui")),
      });
      download(`${baseName}.png`, dataUrl);
      toast.success("poster PNG exported");
    } catch (e) {
      toast.error(e instanceof Error ? `PNG export failed: ${e.message}` : "PNG export failed");
    } finally {
      await setViewport(viewport, { duration: 0 });
      setExporting(false);
    }
  };

  return (
    <div className="mx-auto max-w-[1500px] space-y-4 px-6 py-6">
      <div className="flex flex-col justify-between gap-3 lg:flex-row lg:items-center">
        <div className="flex min-w-0 items-center gap-3">
          <Button asChild variant="ghost" size="icon" className="size-8 shrink-0">
            <Link to="/scratchpads" aria-label="Back to scratchpads">
              <HugeiconsIcon icon={ArrowLeft01Icon} strokeWidth={2} className="size-4" />
            </Link>
          </Button>
          <div className="min-w-0">
            <div className="flex flex-wrap items-center gap-2">
              <h1 className="truncate text-lg font-semibold tracking-tight">{scratchpad.title}</h1>
              <Badge variant="outline" className="font-mono text-[10px]">
                v{scratchpad.version}
              </Badge>
              {scratchpad.archived_at && (
                <Badge
                  variant="outline"
                  className="border-zinc-500/30 bg-zinc-500/10 font-mono text-[10px] text-zinc-500"
                >
                  archived
                </Badge>
              )}
            </div>
            <p className="truncate text-xs text-muted-foreground">
              visual draft only · updated {formatDate(scratchpad.updated_at)} · never writes
              inventory
            </p>
          </div>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          {canEditLayout && (
            <Button
              variant="outline"
              size="sm"
              className="h-8 gap-1.5"
              onClick={() => setResetSignal((n) => n + 1)}
            >
              <HugeiconsIcon icon={Refresh01Icon} strokeWidth={2} className="size-3.5" />
              Reset pins
            </Button>
          )}
          <Button variant="outline" size="sm" className="h-8 gap-1.5" onClick={exportJSON}>
            <HugeiconsIcon icon={Download01Icon} strokeWidth={2} className="size-3.5" />
            JSON
          </Button>
          <Button
            variant="outline"
            size="sm"
            className="h-8 gap-1.5"
            onClick={exportPNG}
            disabled={exporting}
          >
            <HugeiconsIcon icon={Image01Icon} strokeWidth={2} className="size-3.5" />
            {exporting ? "Exporting…" : "PNG poster"}
          </Button>
          {canWrite && (
            <AlertDialog>
              <AlertDialogTrigger asChild>
                <Button
                  variant={scratchpad.archived_at ? "outline" : "secondary"}
                  size="sm"
                  className="h-8 gap-1.5"
                >
                  <HugeiconsIcon icon={Archive01Icon} strokeWidth={2} className="size-3.5" />
                  {scratchpad.archived_at ? "Unarchive" : "Archive"}
                </Button>
              </AlertDialogTrigger>
              <AlertDialogContent>
                <AlertDialogHeader>
                  <AlertDialogTitle>
                    {scratchpad.archived_at ? "Unarchive" : "Archive"} scratchpad?
                  </AlertDialogTitle>
                  <AlertDialogDescription>
                    {scratchpad.archived_at
                      ? "The scratchpad returns to the default list and becomes writable again."
                      : "Archived scratchpads remain readable by direct link, but are hidden from the default list and become read-only."}
                  </AlertDialogDescription>
                </AlertDialogHeader>
                <AlertDialogFooter>
                  <AlertDialogCancel>Cancel</AlertDialogCancel>
                  <AlertDialogAction onClick={() => archive.mutate(!scratchpad.archived_at)}>
                    Confirm
                  </AlertDialogAction>
                </AlertDialogFooter>
              </AlertDialogContent>
            </AlertDialog>
          )}
        </div>
      </div>

      {scratchpad.archived_at && (
        <div className="rounded-xl border border-amber-500/30 bg-amber-500/10 px-4 py-2.5 text-xs text-amber-700 dark:text-amber-300">
          This scratchpad is archived and read-only. Unarchive it to save layout pins or let agents
          update the document.
        </div>
      )}

      <div
        ref={posterRef}
        className="overflow-hidden rounded-2xl border border-border bg-background shadow-sm"
      >
        <header className="border-b border-border px-5 py-4">
          <div className="font-mono text-[10px] font-semibold uppercase tracking-[0.24em] text-indigo-500">
            architecture scratchpad
          </div>
          <h2 className="mt-1 text-xl font-semibold tracking-tight">{doc.meta.title}</h2>
          {doc.meta.subtitle && (
            <p className="mt-1 text-sm text-muted-foreground">{doc.meta.subtitle}</p>
          )}
        </header>
        <div className="h-[620px] border-b border-border">
          <ScratchpadCanvas
            key={scratchpad.id}
            scratchpad={scratchpad}
            canEdit={canEditLayout}
            resetSignal={resetSignal}
          />
        </div>
        <ScratchpadLegend document={doc} />
        <ScratchpadPanels panels={doc.panels ?? []} />
        <footer className="flex flex-col gap-1 border-t border-border px-5 py-3 font-mono text-[10px] text-muted-foreground sm:flex-row sm:items-center sm:justify-between">
          <span>{doc.meta.footer || "agent-authored visual draft"}</span>
          <span>
            {scratchpad.source} ·{" "}
            {scratchpad.created_by_actor_name || scratchpad.created_by_actor_type} · updated{" "}
            {formatDate(scratchpad.updated_at)}
          </span>
        </footer>
      </div>
    </div>
  );
}

export function ScratchpadDetailPage() {
  const { id } = useParams({ strict: false }) as { id: string };
  return (
    <ReactFlowProvider>
      <ScratchpadDetailInner id={id} />
    </ReactFlowProvider>
  );
}
