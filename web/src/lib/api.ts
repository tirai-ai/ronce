import type { APIError } from "./types";

// CSRF: the server sets a readable `ronce_csrf` cookie at login; mutations
// echo it in X-CSRF-Token where it is checked against the session-bound hash.
export function csrfToken(): string {
  const m = document.cookie.match(/(?:^|;\s*)ronce_csrf=([^;]*)/);
  return m ? decodeURIComponent(m[1]) : "";
}

export class ApiError extends Error {
  status: number;
  body: APIError;
  constructor(status: number, body: APIError) {
    super(body.message);
    this.status = status;
    this.body = body;
  }
}

async function req<T>(
  method: string,
  path: string,
  body?: unknown,
  headers?: Record<string, string>,
): Promise<T> {
  const h: Record<string, string> = { ...headers };
  if (body !== undefined) h["Content-Type"] = "application/json";
  if (method !== "GET") h["X-CSRF-Token"] = csrfToken();
  const resp = await fetch("/api/v1" + path, {
    method,
    headers: h,
    body: body !== undefined ? JSON.stringify(body) : undefined,
    credentials: "same-origin",
  });
  const text = await resp.text();
  let json: unknown = null;
  if (text) {
    try {
      json = JSON.parse(text);
    } catch {
      /* non-JSON */
    }
  }
  if (!resp.ok) {
    const err = (json as APIError) ?? {
      code: "http_error",
      message: `HTTP ${resp.status}`,
      request_id: "",
    };
    throw new ApiError(resp.status, err);
  }
  return json as T;
}

export const api = {
  get: <T>(path: string) => req<T>("GET", path),
  post: <T>(path: string, body?: unknown, version?: number) =>
    req<T>(
      "POST",
      path,
      body ?? {},
      version !== undefined ? { "If-Match": String(version) } : undefined,
    ),
  patch: <T>(path: string, body: unknown, version?: number) =>
    req<T>(
      "PATCH",
      path,
      body,
      version !== undefined ? { "If-Match": String(version) } : undefined,
    ),
  del: <T>(path: string, version?: number) =>
    req<T>(
      "DELETE",
      path,
      undefined,
      version !== undefined ? { "If-Match": String(version) } : undefined,
    ),
};

export function qs(params: Record<string, string | number | boolean | undefined | null>): string {
  const p = new URLSearchParams();
  for (const [k, v] of Object.entries(params)) {
    if (v !== undefined && v !== null && v !== "") p.set(k, String(v));
  }
  const s = p.toString();
  return s ? "?" + s : "";
}
