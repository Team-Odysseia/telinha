import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { ApiError, createLobby, getLobby, getVersion, wsUrl } from "./api";

function mockFetch(status: number, body: unknown) {
  const fn = vi.fn().mockResolvedValue(new Response(JSON.stringify(body), { status }));
  vi.stubGlobal("fetch", fn);
  return fn;
}

describe("api", () => {
  beforeEach(() => {
    localStorage.clear();
    vi.stubEnv("VITE_API_URL", "http://localhost:8080");
  });
  afterEach(() => {
    vi.unstubAllGlobals();
    vi.unstubAllEnvs();
  });

  it("createLobby envia o token e devolve o código", async () => {
    const fn = mockFetch(201, { code: "ABCD2345" });
    const code = await createLobby({ name: "Sala", nickname: "ana" });
    expect(code).toBe("ABCD2345");
    const [url, init] = fn.mock.calls[0]!;
    expect(url).toBe("http://localhost:8080/api/lobbies");
    expect(init.method).toBe("POST");
    const body = JSON.parse(init.body);
    expect(body.deviceToken).toMatch(/^[A-Za-z0-9_-]{43}$/);
    expect(body).toMatchObject({ name: "Sala", nickname: "ana" });
    expect(body).not.toHaveProperty("password");
  });

  it("createLobby rejeita com ApiError em 429", async () => {
    mockFetch(429, { error: "rate_limited" });
    const err = await createLobby({ name: "Sala", nickname: "ana" }).catch((e) => e);
    expect(err).toBeInstanceOf(ApiError);
    expect(err).toMatchObject({ code: "rate_limited", status: 429 });
  });

  it("getLobby traduz 404 em lobby_not_found", async () => {
    mockFetch(404, { error: "lobby_not_found" });
    await expect(getLobby("NAOEXIST")).rejects.toMatchObject({ code: "lobby_not_found", status: 404 });
  });

  it("getLobby devolve os dados da sala", async () => {
    mockFetch(200, { code: "ABCD2345", name: "Sala", hasPassword: true });
    await expect(getLobby("ABCD2345")).resolves.toEqual({ code: "ABCD2345", name: "Sala", hasPassword: true });
  });

  it("getVersion busca /api/version", async () => {
    const fn = mockFetch(200, { protocol: 2, server: "abc1234", latestApp: "0.1.12" });
    await expect(getVersion()).resolves.toEqual({ protocol: 2, server: "abc1234", latestApp: "0.1.12" });
    expect(fn.mock.calls[0]![0]).toBe("http://localhost:8080/api/version");
  });

  it("wsUrl troca https por wss", () => {
    vi.stubEnv("VITE_API_URL", "https://api.x.com");
    expect(wsUrl()).toBe("wss://api.x.com/ws");
    vi.stubEnv("VITE_API_URL", "http://localhost:8080/");
    expect(wsUrl()).toBe("ws://localhost:8080/ws");
  });
});
