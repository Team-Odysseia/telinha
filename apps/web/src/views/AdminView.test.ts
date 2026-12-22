import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import AdminView from "./AdminView.vue";

const overview = {
  usage: { periodStart: "2026-12-01", egressGB: 123.4, freeGB: 1000, lockGB: 900, warnPercent: 75, locked: false, override: false, projectedGB: 246.8 },
  settings: { lockGB: 900, warnPercent: 75, qualityCap: "720p", defaultMaxMembers: 15 },
  rooms: [{ code: "SALA0001", name: "Sala da Ana", streams: 1, members: [{ id: "d1", nickname: "ana", ip: "203.0.113.1", isOwner: true, streaming: true }] }],
};

function respond(status: number, body?: unknown) {
  return Promise.resolve(new Response(body === undefined ? null : JSON.stringify(body), { status }));
}

describe("AdminView", () => {
  let fetchMock: ReturnType<typeof vi.fn>;
  beforeEach(() => {
    sessionStorage.clear();
    vi.stubEnv("VITE_API_URL", "http://api");
    fetchMock = vi.fn((url: string, init?: RequestInit) => {
      const auth = (init?.headers as Record<string, string>)?.Authorization;
      if (auth !== "Bearer certo") return respond(401, { error: "unauthorized" });
      if (url.endsWith("/overview")) return respond(200, overview);
      if (url.endsWith("/bans")) return respond(200, []);
      if (url.endsWith("/budget/unlock")) return respond(409, { error: "over_free_tier" });
      return respond(204);
    });
    vi.stubGlobal("fetch", fetchMock);
    vi.stubGlobal("confirm", () => true);
  });
  afterEach(() => {
    vi.unstubAllEnvs();
    vi.unstubAllGlobals();
  });

  async function login(secret: string) {
    const w = mount(AdminView);
    await w.get('input[name="secret"]').setValue(secret);
    await w.get("form").trigger("submit");
    await flushPromises();
    return w;
  }

  it("segredo errado mostra o erro", async () => {
    const w = await login("errado");
    expect(w.text()).toContain("Segredo incorreto");
    expect(sessionStorage.getItem("telinha.adminSecret")).toBeNull();
  });

  it("mostra o consumo, as salas e a projeção", async () => {
    const w = await login("certo");
    expect(w.text()).toContain("123,4 / 1000 GB");
    expect(w.text()).toContain("246,8 GB");
    expect(w.text()).toContain("Liberado");
    expect(w.text()).toContain("Sala da Ana");
    expect(w.text()).toContain("203.0.113.1");
    expect(w.text()).not.toContain("Acima do aviso");
  });

  it("acima do aviso mostra o alerta", async () => {
    overview.usage.egressGB = 800;
    const w = await login("certo");
    overview.usage.egressGB = 123.4;
    expect(w.text()).toContain("Acima do aviso");
  });

  it("Apagar sala chama DELETE", async () => {
    const w = await login("certo");
    const btn = w.findAll("button").find((b) => b.text() === "Apagar sala")!;
    await btn.trigger("click");
    await flushPromises();
    expect(fetchMock).toHaveBeenCalledWith("http://api/api/admin/rooms/SALA0001", expect.objectContaining({ method: "DELETE" }));
  });

  it("destravar acima do plano gratuito explica o motivo", async () => {
    overview.usage.locked = true;
    const w = await login("certo");
    overview.usage.locked = false;
    await w.findAll("button").find((b) => b.text() === "Destravar")!.trigger("click");
    await flushPromises();
    expect(w.text()).toContain("passou do plano gratuito");
  });
});
