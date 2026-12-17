import {
  createRootRoute,
  createRoute,
  createRouter,
  Outlet,
  redirect,
} from "@tanstack/react-router";
import type { QueryClient } from "@tanstack/react-query";
import * as v from "valibot";

import { AppShell } from "@/components/app-shell";
import { api } from "@/lib/api";
import { LoginPage } from "@/pages/login";
import { SetupPage } from "@/pages/setup";
import { DashboardPage } from "@/pages/dashboard";
import { ENVS, InventoryPage, STATUSES } from "@/pages/inventory";
import { ResourceDetailPage } from "@/pages/resource-detail";
import { TopologyPage } from "@/pages/topology";
import { ImpactPage } from "@/pages/impact";
import { SettingsPage } from "@/pages/settings";

// Enum-ish search param that tolerates bad values: anything outside the
// allowed list is dropped to undefined instead of failing validation, so a
// hand-edited or stale URL never breaks navigation.
const optEnum = <const T extends readonly string[]>(opts: T) =>
  v.optional(
    v.pipe(
      v.unknown(),
      v.transform((s): T[number] | undefined =>
        typeof s === "string" && (opts as readonly string[]).includes(s)
          ? (s as T[number])
          : undefined,
      ),
    ),
  );

const inventorySearch = v.object({
  q: v.optional(v.string()),
  kind: v.optional(v.string()),
  environment: optEnum(ENVS),
  status: optEnum(STATUSES),
  owner: v.optional(v.string()),
});

async function ensureSession(qc: QueryClient) {
  // Cheap session probe; /auth/me is the source of truth.
  const me = await qc.query({
    queryKey: ["me"],
    queryFn: async () => {
      try {
        return (await api.get<{ data: unknown }>("/auth/me")).data;
      } catch {
        return null;
      }
    },
    staleTime: 15_000,
  });
  if (!me) throw redirect({ to: "/login" });
  return me;
}

export function buildRouter(queryClient: QueryClient) {
  const rootRoute = createRootRoute({ component: Outlet });

  const loginRoute = createRoute({
    getParentRoute: () => rootRoute,
    path: "/login",
    component: LoginPage,
  });

  const setupRoute = createRoute({
    getParentRoute: () => rootRoute,
    path: "/setup",
    component: SetupPage,
  });

  const appRoute = createRoute({
    getParentRoute: () => rootRoute,
    id: "app",
    beforeLoad: () => ensureSession(queryClient),
    component: AppShell,
  });

  const dashboardRoute = createRoute({
    getParentRoute: () => appRoute,
    path: "/",
    component: DashboardPage,
  });
  const inventoryRoute = createRoute({
    getParentRoute: () => appRoute,
    path: "/inventory",
    validateSearch: (search) => v.parse(inventorySearch, search),
    component: InventoryPage,
  });
  const resourceRoute = createRoute({
    getParentRoute: () => appRoute,
    path: "/resources/$id",
    component: ResourceDetailPage,
  });
  const topologyRoute = createRoute({
    getParentRoute: () => appRoute,
    path: "/topology",
    component: TopologyPage,
  });
  const impactRoute = createRoute({
    getParentRoute: () => appRoute,
    path: "/impact",
    component: ImpactPage,
  });
  const settingsRoute = createRoute({
    getParentRoute: () => appRoute,
    path: "/settings",
    component: SettingsPage,
  });

  const routeTree = rootRoute.addChildren([
    loginRoute,
    setupRoute,
    appRoute.addChildren([
      dashboardRoute,
      inventoryRoute,
      resourceRoute,
      topologyRoute,
      impactRoute,
      settingsRoute,
    ]),
  ]);

  return createRouter({ routeTree });
}
