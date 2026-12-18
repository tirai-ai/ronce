import { useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from "@/components/ui/dialog";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Textarea } from "@/components/ui/textarea";
import { api, ApiError } from "@/lib/api";

export function GapIgnoreDialog({ resourceId, issue }: { resourceId: string; issue: string }) {
  const qc = useQueryClient();
  const [open, setOpen] = useState(false);
  const [reason, setReason] = useState("");
  const [duration, setDuration] = useState("permanent");
  const ignore = useMutation({
    mutationFn: () =>
      api.post(`/resources/${resourceId}/gaps/${issue}/ignore`, {
        reason: reason.trim() || undefined,
        expires_at:
          duration === "permanent"
            ? undefined
            : new Date(Date.now() + Number(duration) * 86_400_000).toISOString(),
      }),
    onSuccess: async () => {
      await Promise.all(
        ["gaps", "dashboard", "resources", "history", "audit"].map((key) =>
          qc.invalidateQueries({ queryKey: [key] }),
        ),
      );
      toast.success("Gap ignored");
      setOpen(false);
      setReason("");
      setDuration("permanent");
    },
    onError: (error) =>
      toast.error(error instanceof ApiError ? error.body.message : "Could not ignore gap"),
  });
  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogTrigger asChild>
        <Button size="sm" variant="ghost" className="shrink-0">
          Ignore
        </Button>
      </DialogTrigger>
      <DialogContent className="max-w-md">
        <DialogHeader>
          <DialogTitle>Ignore documentation gap</DialogTitle>
          <DialogDescription>{issue.replaceAll("_", " ")}</DialogDescription>
        </DialogHeader>
        <div className="space-y-3">
          <div className="space-y-1.5">
            <Label htmlFor="gap-reason">Reason (optional)</Label>
            <Textarea
              id="gap-reason"
              value={reason}
              onChange={(e) => setReason(e.target.value)}
              maxLength={2000}
              placeholder="Why can this check be ignored?"
            />
          </div>
          <div className="space-y-1.5">
            <Label>Duration</Label>
            <Select value={duration} onValueChange={setDuration}>
              <SelectTrigger>
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="permanent">Permanent</SelectItem>
                <SelectItem value="1">1 day</SelectItem>
                <SelectItem value="7">7 days</SelectItem>
                <SelectItem value="30">30 days</SelectItem>
                <SelectItem value="90">90 days</SelectItem>
              </SelectContent>
            </Select>
          </div>
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={() => setOpen(false)}>
            Cancel
          </Button>
          <Button onClick={() => ignore.mutate()} disabled={ignore.isPending}>
            {ignore.isPending ? "Ignoring…" : "Ignore gap"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
