import { beforeEach, describe, expect, it, vi } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { nextTick } from "vue";
import PairDialog from "./PairDialog.vue";
import AppStreamButton from "./AppStreamButton.vue";
import { useRoomStore } from "../stores/room";

const ME = { id: "a", nickname: "ana", isOwner: true, canShare: true, joinedAt: "2026-12-21T10:00:00Z" };

function setup() {
  const pinia = createPinia();
  setActivePinia(pinia);
  const s = useRoomStore();
  s.you = "a";
  s.members = [ME];
  s.lobby = { code: "SALA0001", name: "S", hasPassword: false, sharePolicy: "everyone", maxMembers: 15 };
  const send = vi.spyOn(s, "send").mockImplementation(() => {});
  return { pinia, s, send };
}

describe("pareamento com o app", () => {
  beforeEach(() => {
    document.body.innerHTML = "";
  });

  it("mostra o código e o deep link", async () => {
    const { pinia, s, send } = setup();
    const w = mount(PairDialog, { props: { open: true }, global: { plugins: [pinia] }, attachTo: document.body });
    await flushPromises();
    expect(send).toHaveBeenCalledWith("create_pairing_code");
    s.apply({ type: "pairing_code", payload: { code: "K7QM-4TX2", expiresAt: "2026-12-21T12:10:00Z" } });
    await nextTick();
    expect(document.body.textContent).toContain("K7QM-4TX2");
    const link = document.querySelector('a[href^="telinha://"]') as HTMLAnchorElement;
    expect(link.getAttribute("href")).toBe("telinha://pair?code=K7QM-4TX2");
    w.unmount();
  });

  it("fecha o diálogo quando o app conecta", async () => {
    const { pinia, s } = setup();
    const w = mount(PairDialog, { props: { open: true }, global: { plugins: [pinia] }, attachTo: document.body });
    s.apply({ type: "app_status", payload: { online: true } });
    await nextTick();
    expect(w.emitted("update:open")?.at(-1)).toEqual([false]);
    w.unmount();
  });

  it("com app online pede stream_request", async () => {
    const { pinia, s, send } = setup();
    s.apply({ type: "app_status", payload: { online: true } });
    const w = mount(AppStreamButton, { global: { plugins: [pinia] }, attachTo: document.body });
    await w.get("button").trigger("click");
    expect(send).toHaveBeenCalledWith("stream_request");
    expect(document.body.textContent).not.toContain("Parear o app");
    w.unmount();
  });

  it("sem app abre o pareamento", async () => {
    const { pinia, send } = setup();
    const w = mount(AppStreamButton, { global: { plugins: [pinia] }, attachTo: document.body });
    await w.get("button").trigger("click");
    await flushPromises();
    expect(send).toHaveBeenCalledWith("create_pairing_code");
    expect(document.body.textContent).toContain("Parear o app");
    w.unmount();
  });

  it("transmitindo pelo app mostra Parar, que envia stream_stop", async () => {
    const { pinia, s, send } = setup();
    s.apply({ type: "app_status", payload: { online: true } });
    s.apply({ type: "stream_started", payload: { id: "st1", memberId: "a", hasAudio: false, viewers: 0, startedAt: "" } });
    const w = mount(AppStreamButton, { global: { plugins: [pinia] }, attachTo: document.body });
    await nextTick();
    const stop = w.findAll("button").find((b) => b.text().includes("Parar"))!;
    await stop.trigger("click");
    expect(send).toHaveBeenCalledWith("stream_stop");
    w.unmount();
  });

  it("desparear envia unpair_app", async () => {
    const { pinia, s, send } = setup();
    s.apply({ type: "app_status", payload: { online: true } });
    vi.stubGlobal("confirm", () => true);
    const w = mount(AppStreamButton, { global: { plugins: [pinia] }, attachTo: document.body });
    await w.get('[data-test="unpair"]').trigger("click");
    expect(send).toHaveBeenCalledWith("unpair_app");
    vi.unstubAllGlobals();
    w.unmount();
  });
});
