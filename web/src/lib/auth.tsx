import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { api, ApiError } from "./api";
import type { AuthProvider, Me, Permission, User } from "./types";

export type { Me };

export function useMe() {
  return useQuery({
    queryKey: ["me"],
    queryFn: async () => {
      try {
        return (await api.get<{ data: Me }>("/auth/me")).data;
      } catch (e) {
        if (e instanceof ApiError && e.status === 401) return null;
        throw e;
      }
    },
    staleTime: 30_000,
    retry: false,
  });
}

// can checks the caller's effective permissions from /auth/me — the
// same RBAC matrix the server enforces, mirrored for UI gating.
export function can(me: Me | null | undefined, perm: Permission): boolean {
  return !!me?.permissions?.includes(perm);
}

export function useAuthProviders() {
  return useQuery({
    queryKey: ["auth-providers"],
    queryFn: async () => (await api.get<{ data: AuthProvider[] }>("/auth/providers")).data,
    staleTime: 60_000,
    retry: false,
  });
}

export function useSetupRequired() {
  return useQuery({
    queryKey: ["setup-required"],
    queryFn: async () =>
      (await api.get<{ data: { required: boolean; seed_available: boolean } }>("/auth/setup")).data,
    staleTime: 30_000,
    retry: false,
  });
}

export function useLogin() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (in_: { username: string; password: string }) =>
      api.post<{ data: { user: User; csrf_token: string } }>("/auth/login", in_),
    onSuccess: () => qc.invalidateQueries(),
  });
}

export function useLogout() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: () => api.post("/auth/logout"),
    onSuccess: () => {
      qc.clear();
      window.location.href = "/login";
    },
  });
}
