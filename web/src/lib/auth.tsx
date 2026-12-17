import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { api, ApiError } from "./api";
import type { User } from "./types";

export interface Me {
  user?: User;
  actor: { type: string; id: string; name: string; role: string };
}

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

export function useSetupRequired() {
  return useQuery({
    queryKey: ["setup-required"],
    queryFn: async () =>
      (await api.get<{ data: { required: boolean } }>("/auth/setup")).data.required,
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
