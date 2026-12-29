import { describe, expect, it } from "vitest";
import { createMemoryHistory } from "vue-router";
import { createAppRouter } from "./router";

describe("router", () => {
  it("resolve / para home", () => {
    const r = createAppRouter(createMemoryHistory());
    expect(r.resolve("/").name).toBe("home");
  });

  it("resolve /l/:code para lobby", () => {
    const r = createAppRouter(createMemoryHistory());
    const res = r.resolve("/l/ABCD2345");
    expect(res.name).toBe("lobby");
    expect(res.params.code).toBe("ABCD2345");
  });

  it("resolve /baixar", () => {
    const r = createAppRouter(createMemoryHistory());
    expect(r.resolve("/baixar").name).toBe("download");
  });

  it("redireciona rotas desconhecidas para /", async () => {
    const r = createAppRouter(createMemoryHistory());
    await r.push("/qualquer");
    expect(r.currentRoute.value.path).toBe("/");
  });
});
