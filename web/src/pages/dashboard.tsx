import { useQuery } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { AlertTriangle } from "lucide-react";
import { Badge } from "@/components/ui/badge";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Skeleton } from "@/components/ui/skeleton";
import { StatusBadge, KindBadge } from "@/components/badges";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { api } from "@/lib/api";
import type { Dashboard, DocumentationGap } from "@/lib/types";

export function DashboardPage() {
  const { data, isLoading } = useQuery({
    queryKey: ["dashboard"],
    queryFn: async () => (await api.get<{ data: Dashboard }>("/dashboard")).data,
  });
  const { data: gaps } = useQuery({
    queryKey: ["gaps"],
    queryFn: async () => (await api.get<{ data: DocumentationGap[] }>("/gaps")).data,
  });

  if (isLoading) {
    return (
      <div className="space-y-6">
        <Skeleton className="h-8 w-48" />
        <div className="grid grid-cols-2 gap-4 lg:grid-cols-4">
          {[...Array(4)].map((_, i) => (
            <Skeleton key={i} className="h-24" />
          ))}
        </div>
        <Skeleton className="h-64" />
      </div>
    );
  }

  return (
    <div className="space-y-6">
      <div>
        <h1 className="text-xl font-semibold tracking-tight">Dashboard</h1>
        <p className="text-sm text-muted-foreground">Infrastructure inventory overview</p>
      </div>

      <div className="grid grid-cols-2 gap-4 lg:grid-cols-4">
        <StatCard label="Resources" value={data?.total ?? 0} />
        <StatCard label="Relationships" value={data?.edges ?? 0} />
        <StatCard label="Kinds" value={Object.keys(data?.counts ?? {}).length} />
        <StatCard
          label="Doc gaps"
          value={data?.documentation_gaps ?? 0}
          warn={(data?.documentation_gaps ?? 0) > 0}
        />
      </div>

      <div className="grid gap-6 lg:grid-cols-2">
        <Card>
          <CardHeader>
            <CardTitle className="text-base">By kind</CardTitle>
          </CardHeader>
          <CardContent className="flex flex-wrap gap-2">
            {Object.entries(data?.counts ?? {}).map(([k, n]) => (
              <Link key={k} to="/inventory" search={{ kind: k }} className="no-underline">
                <Badge variant="secondary" className="gap-1.5 px-2.5 py-1 text-sm">
                  {k} <span className="font-semibold">{n}</span>
                </Badge>
              </Link>
            ))}
            {Object.keys(data?.counts ?? {}).length === 0 && (
              <p className="text-sm text-muted-foreground">No resources yet.</p>
            )}
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle className="text-base">Recently changed</CardTitle>
          </CardHeader>
          <CardContent className="p-0">
            <Table>
              <TableBody>
                {(data?.recently_changed ?? []).slice(0, 6).map((r) => (
                  <TableRow key={r.id}>
                    <TableCell className="w-28">
                      <KindBadge kind={r.kind} />
                    </TableCell>
                    <TableCell>
                      <Link
                        to="/resources/$id"
                        params={{ id: r.id }}
                        className="font-medium hover:underline"
                      >
                        {r.name}
                      </Link>
                    </TableCell>
                    <TableCell className="w-24">
                      <StatusBadge status={r.status} />
                    </TableCell>
                    <TableCell className="w-36 text-xs text-muted-foreground">
                      {new Date(r.updated_at).toLocaleString()}
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </CardContent>
        </Card>
      </div>

      <Card>
        <CardHeader className="flex-row items-center justify-between">
          <div>
            <CardTitle className="text-base">Documentation gaps</CardTitle>
            <CardDescription>
              Missing owner, backup docs, unknown status or stale verification. Missing docs are not
              proof of missing operational backup.
            </CardDescription>
          </div>
        </CardHeader>
        <CardContent className="p-0">
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>Resource</TableHead>
                <TableHead>Kind</TableHead>
                <TableHead>Issues</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {(gaps ?? []).slice(0, 10).map((g) => (
                <TableRow key={g.resource.id}>
                  <TableCell>
                    <Link
                      to="/resources/$id"
                      params={{ id: g.resource.id }}
                      className="font-medium hover:underline"
                    >
                      {g.resource.name}
                    </Link>
                  </TableCell>
                  <TableCell>
                    <KindBadge kind={g.resource.kind} />
                  </TableCell>
                  <TableCell className="space-x-1">
                    {g.issues.map((i) => (
                      <Badge key={i} variant="outline" className="text-amber-600">
                        <AlertTriangle className="mr-1 size-3" />
                        {i.replaceAll("_", " ")}
                      </Badge>
                    ))}
                  </TableCell>
                </TableRow>
              ))}
              {(gaps ?? []).length === 0 && (
                <TableRow>
                  <TableCell colSpan={3} className="py-8 text-center text-sm text-muted-foreground">
                    No documentation gaps found.
                  </TableCell>
                </TableRow>
              )}
            </TableBody>
          </Table>
        </CardContent>
      </Card>
    </div>
  );
}

function StatCard({ label, value, warn }: { label: string; value: number; warn?: boolean }) {
  return (
    <Card>
      <CardContent className="flex items-center justify-between p-4">
        <div>
          <div className="text-xs font-medium uppercase tracking-wide text-muted-foreground">
            {label}
          </div>
          <div className="mt-1 text-2xl font-semibold tabular-nums">{value}</div>
        </div>
        {warn && <AlertTriangle className="size-5 text-amber-500" />}
      </CardContent>
    </Card>
  );
}
