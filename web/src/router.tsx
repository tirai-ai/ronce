import {
  createRootRoute,
  createRoute,
  createRouter,
  lazyRouteComponent,
  Outlet,
  redirect,
} from "@tanstack/react-router";
import type { QueryClient } from "@tanstack/react-query";
import * as v from "valibot";

import { AppShell } from "@/components/app-shell";
import { api } from "@/lib/api";
import { ENVS, STATUSES } from "@/lib/types";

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
    component: lazyRouteComponent(() => import("@/pages/login"), "LoginPage"),
  });

  const setupRoute = createRoute({
    getParentRoute: () => rootRoute,
    path: "/setup",
    component: lazyRouteComponent(() => import("@/pages/setup"), "SetupPage"),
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
    component: lazyRouteComponent(() => import("@/pages/dashboard"), "DashboardPage"),
  });
  const inventoryRoute = createRoute({
    getParentRoute: () => appRoute,
    path: "/inventory",
    validateSearch: (search) => v.parse(inventorySearch, search),
    component: lazyRouteComponent(() => import("@/pages/inventory"), "InventoryPage"),
  });
  const resourceRoute = createRoute({
    getParentRoute: () => appRoute,
    path: "/resources/$id",
    component: lazyRouteComponent(() => import("@/pages/resource-detail"), "ResourceDetailPage"),
  });
  const topologyRoute = createRoute({
    getParentRoute: () => appRoute,
    path: "/topology",
    component: lazyRouteComponent(() => import("@/pages/topology"), "TopologyPage"),
  });
  const impactRoute = createRoute({
    getParentRoute: () => appRoute,
    path: "/impact",
    component: lazyRouteComponent(() => import("@/pages/impact"), "ImpactPage"),
  });
  const settingsRoute = createRoute({
    getParentRoute: () => appRoute,
    path: "/settings",
    component: lazyRouteComponent(() => import("@/pages/settings"), "SettingsPage"),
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
