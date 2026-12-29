import { beforeEach, describe, expect, it, vi } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia } from "pinia";
import { createMemoryHistory } from "vue-router";
import { createAppRouter } from "../router";
import HomeView from "./HomeView.vue";

async function setup() {
  const router = createAppRouter(createMemoryHistory());
  await router.push("/");
  const w = mount(HomeView, { global: { plugins: [createPinia(), router] } });
  return { router, w };
}

const entrar = (w: Awaited<ReturnType<typeof setup>>["w"]) => w.findAll("form")[1]!;

describe("HomeView", () => {
  beforeEach(() => localStorage.clear());

  it("mostra criar e entrar lado a lado, e o download", async () => {
    const { w } = await setup();
    expect(w.findAll("h2").map((h) => h.text())).toEqual(["Criar uma sala", "Entrar numa sala"]);
    expect(w.get('[data-test="home-download"]').attributes("href")).toMatch(/Telinha\.exe$/);
    expect(w.text()).toContain("Como instalar");
    expect(w.text()).not.toContain("abra o link");
  });

  it("entra pelo link colado", async () => {
    const { router, w } = await setup();
    await w.get('input[name="invite"]').setValue("https://telinha.app/l/k7qm4tx2");
    await entrar(w).trigger("submit");
    // A rota da sala é carregada sob demanda: a primeira importação pode demorar.
    await vi.waitFor(() => expect(router.currentRoute.value.name).toBe("lobby"), { timeout: 5000 });
    expect(router.currentRoute.value.params.code).toBe("K7QM4TX2");
  });

  it("código inválido mostra erro e não sai da home", async () => {
    const { router, w } = await setup();
    await w.get('input[name="invite"]').setValue("ABC");
    await entrar(w).trigger("submit");
    await flushPromises();
    expect(w.get('[data-test="invite-error"]').text()).toContain("Código ou link inválido");
    expect(router.currentRoute.value.name).toBe("home");
  });
});
