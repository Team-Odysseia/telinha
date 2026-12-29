import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { createPinia, setActivePinia } from "pinia";
import { useRoomStore } from "./room";
import { useVersionStore } from "./version";

vi.mock("../lib/version", async (orig) => {
  const mod = await orig<typeof import("../lib/version")>();
  return { ...mod, WEB_VERSION: "abc1234" };
});

function mockFetch(routes: Record<string, unknown>) {
  const fn = vi.fn(async (url: string, _init?: RequestInit) => {
    const path = Object.keys(routes).find((p) => url.endsWith(p));
    if (!path) return new Response("{}", { status: 404 });
    return new Response(JSON.stringify(routes[path]), { status: 200 });
  });
  vi.stubGlobal("fetch", fn);
  return fn;
}

describe("version store", () => {
  beforeEach(() => {
    setActivePinia(createPinia());
    vi.stubEnv("VITE_API_URL", "http://localhost:8080");
  });
  afterEach(() => {
    vi.unstubAllGlobals();
    vi.unstubAllEnvs();
  });

  it("deploy novo do site oferece recarregar; dispensar esconde até a próxima checagem", async () => {
    // O build carregado é o que o version.json dizia na primeira checagem.
    const routes: Record<string, unknown> = {
      "/api/version": { protocol: 2, server: "s", latestApp: "0.1.12" },
      "/version.json": { version: "abc1234", build: "b1" },
    };
    const fn = mockFetch(routes);
    const v = useVersionStore();
    await v.check();
    expect(fn.mock.calls.find((c) => c[0] === "/version.json")?.[1]).toEqual({ cache: "no-store" });
    expect(v.updateAvailable).toBe(false);
    routes["/version.json"] = { version: "def5678", build: "b2" };
    await v.check();
    expect(v.updateAvailable).toBe(true);
    v.dismissUpdate();
    expect(v.updateAvailable).toBe(false);
    await v.check();
    expect(v.updateAvailable).toBe(true);
  });

  it("merge que não muda o site (outro commit, mesmo build): sem aviso", async () => {
    const routes: Record<string, unknown> = {
      "/api/version": { protocol: 2, server: "s", latestApp: "" },
      "/version.json": { version: "abc1234", build: "b1" },
    };
    mockFetch(routes);
    const v = useVersionStore();
    await v.check();
    routes["/version.json"] = { version: "def5678", build: "b1" };
    await v.check();
    expect(v.updateAvailable).toBe(false);
    expect(v.problems).toEqual([]);
  });

  it("acusa o app conectado desatualizado", async () => {
    mockFetch({ "/api/version": { protocol: 2, server: "s", latestApp: "0.1.12" }, "/version.json": { version: "abc1234", build: "b1" } });
    const v = useVersionStore();
    await v.check();
    const room = useRoomStore();
    room.appOnline = true;
    room.appVersion = "0.1.10";
    room.appProtocol = 2;
    expect(v.problems.map((p) => p.message)).toEqual([
      "O app está na 0.1.10; a atual é 0.1.12. Clique em Verificar atualizações no app.",
    ]);
    room.appOnline = false;
    expect(v.problems).toEqual([]);
  });

  it("falha de rede não acusa nada", async () => {
    vi.stubGlobal("fetch", vi.fn().mockRejectedValue(new Error("x")));
    const v = useVersionStore();
    await v.check();
    expect(v.server).toBeNull();
    expect(v.updateAvailable).toBe(false);
    expect(v.problems).toEqual([]);
  });
});
