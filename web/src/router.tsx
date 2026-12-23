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
import { ENVS, OSI_LAYERS, STATUSES, type OSILayer } from "@/lib/types";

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
  layer: optEnum(OSI_LAYERS),
  environment: optEnum(ENVS),
  status: optEnum(STATUSES),
  attention: v.optional(
    v.pipe(
      v.unknown(),
      v.transform((s) => (s === true || s === "true" ? true : undefined)),
    ),
  ),
});

const topologySearch = v.object({
  view: optEnum(["flow", "layers"] as const),
  root: v.optional(v.string()),
  sel: v.optional(v.string()),
  kinds: v.optional(v.string()),
  depth: v.optional(
    v.pipe(
      v.unknown(),
      v.transform((s) => {
        const n = Number(s);
        return Number.isInteger(n) && n >= 1 && n <= 5 ? n : undefined;
      }),
    ),
  ),
  layers: v.optional(
    v.pipe(
      v.unknown(),
      v.transform((s): OSILayer[] | undefined =>
        Array.isArray(s)
          ? s.filter((x): x is OSILayer => (OSI_LAYERS as readonly string[]).includes(x as string))
          : undefined,
      ),
    ),
  ),
  drill: optEnum(OSI_LAYERS),
});

const auditSearch = v.object({
  action: v.optional(v.string()),
  entity_type: v.optional(v.string()),
  since: v.optional(v.string()),
  until: v.optional(v.string()),
});

const settingsSearch = v.object({
  tab: optEnum(["account", "users", "tokens", "data", "audit"] as const),
});

const resourceDetailSearch = v.object({
  dialog: optEnum(["edit", "rel"] as const),
  preset: v.optional(v.string()),
});

const impactSearch = v.object({
  resource: v.optional(v.string()),
  depth: v.optional(
    v.pipe(
      v.unknown(),
      v.transform((s) => {
        const n = Number(s);
        return Number.isInteger(n) && n >= 1 && n <= 10 ? n : undefined;
      }),
    ),
  ),
  contains: v.optional(
    v.pipe(
      v.unknown(),
      v.transform((s) =>
        s === true || s === "true" ? true : s === false || s === "false" ? false : undefined,
      ),
    ),
  ),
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
    validateSearch: (search) => v.parse(v.object({ error: v.optional(v.string()) }), search),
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
    validateSearch: (search) => v.parse(resourceDetailSearch, search),
    component: lazyRouteComponent(() => import("@/pages/resource-detail"), "ResourceDetailPage"),
  });
  const topologyRoute = createRoute({
    getParentRoute: () => appRoute,
    path: "/topology",
    validateSearch: (search) => v.parse(topologySearch, search),
    component: lazyRouteComponent(() => import("@/pages/topology"), "TopologyPage"),
  });
  const scratchpadsRoute = createRoute({
    getParentRoute: () => appRoute,
    path: "/scratchpads",
    component: lazyRouteComponent(() => import("@/pages/scratchpads"), "ScratchpadsPage"),
  });
  const scratchpadDetailRoute = createRoute({
    getParentRoute: () => appRoute,
    path: "/scratchpads/$id",
    component: lazyRouteComponent(
      () => import("@/pages/scratchpad-detail"),
      "ScratchpadDetailPage",
    ),
  });
  const impactRoute = createRoute({
    getParentRoute: () => appRoute,
    path: "/impact",
    validateSearch: (search) => v.parse(impactSearch, search),
    component: lazyRouteComponent(() => import("@/pages/impact"), "ImpactPage"),
  });
  const glossaryRoute = createRoute({
    getParentRoute: () => appRoute,
    path: "/glossary",
    component: lazyRouteComponent(() => import("@/pages/glossary"), "GlossaryPage"),
  });
  const auditRoute = createRoute({
    getParentRoute: () => appRoute,
    path: "/audit",
    validateSearch: (search) => v.parse(auditSearch, search),
    component: lazyRouteComponent(() => import("@/pages/audit"), "AuditPage"),
  });
  const settingsRoute = createRoute({
    getParentRoute: () => appRoute,
    path: "/settings",
    validateSearch: (search) => v.parse(settingsSearch, search),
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
      scratchpadsRoute,
      scratchpadDetailRoute,
      impactRoute,
      glossaryRoute,
      auditRoute,
      settingsRoute,
    ]),
  ]);

  return createRouter({ routeTree });
}
