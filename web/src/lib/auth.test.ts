import { describe, expect, it } from "vitest";

import { can } from "./auth";
import type { Me } from "./types";

const me = (permissions: string[]): Me =>
  ({ actor: { type: "user", id: "u1", name: "u", role: "viewer" }, permissions }) as Me;

describe("can", () => {
  it("returns false without a session", () => {
    expect(can(null, "graph:read")).toBe(false);
    expect(can(undefined, "graph:read")).toBe(false);
  });

  it("returns false when permissions are absent", () => {
    expect(can({ actor: { type: "token", id: "t" } } as Me, "graph:read")).toBe(false);
  });

  it("checks membership only — no role inference", () => {
    const viewer = me(["graph:read"]);
    expect(can(viewer, "graph:read")).toBe(true);
    expect(can(viewer, "graph:write")).toBe(false);
    expect(can(viewer, "users:manage")).toBe(false);
  });

  it("distinguishes the management permissions", () => {
    const admin = me([
      "graph:read",
      "graph:write",
      "graph:retire",
      "audit:read",
      "users:manage",
      "tokens:manage",
    ]);
    expect(can(admin, "users:manage")).toBe(true);
    expect(can(admin, "tokens:manage")).toBe(true);

    const editor = me(["graph:read", "graph:write"]);
    expect(can(editor, "audit:read")).toBe(false);
    expect(can(editor, "users:manage")).toBe(false);
  });
});
