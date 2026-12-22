import { beforeEach, describe, expect, it, vi } from "vitest";
import { mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { nextTick } from "vue";
import StreamTile from "./StreamTile.vue";
import { useRoomStore } from "../stores/room";
import { useMediaStore } from "../stores/media";

const B = { id: "b", nickname: "bia", isOwner: false, canShare: true, joinedAt: "2026-12-21T10:01:00Z" };

function setup(phase: "connecting" | "live", layer: "high" | "low" = "high") {
  const pinia = createPinia();
  setActivePinia(pinia);
  const room = useRoomStore();
  room.you = "a";
  room.members = [B];
  const media = useMediaStore();
  media.streams = { s1: { id: "s1", memberId: "b", hasAudio: true, viewers: 1, startedAt: "2026-12-21T10:05:00Z" } };
  media.watching = { s1: { phase, layer, forcedLow: false, stream: null } };
  const w = mount(StreamTile, { props: { streamId: "s1" }, global: { plugins: [pinia] } });
  return { media, w };
}

describe("StreamTile", () => {
  beforeEach(() => {
    document.body.innerHTML = "";
  });

  it("mostra Conectando… enquanto negocia, e o nome de quem transmite", () => {
    const { w } = setup("connecting");
    expect(w.text()).toContain("Conectando…");
    expect(w.text()).toContain("bia");
  });

  it("mostra a camada recebida", async () => {
    const { media, w } = setup("live", "high");
    expect(w.get("[data-layer]").text()).toBe("720p");
    media.watching.s1!.layer = "low";
    await nextTick();
    expect(w.get("[data-layer]").text()).toBe("360p");
    expect(w.text()).not.toContain("Conectando…");
  });

  it("Forçar 360p chama a store", async () => {
    const { media, w } = setup("live");
    const spy = vi.spyOn(media, "setForcedLow").mockImplementation(() => {});
    await w.get('input[name="forceLow"]').setValue(true);
    expect(spy).toHaveBeenCalledWith("s1", true);
  });

  it("o volume e o mudo mudam o vídeo", async () => {
    const { w } = setup("live");
    const video = w.get("video").element as HTMLVideoElement;
    await w.get('input[name="volume"]').setValue("30");
    expect(video.volume).toBeCloseTo(0.3);
    await w.get('button[aria-label="Silenciar"]').trigger("click");
    expect(video.muted).toBe(true);
  });

  it("fechar para de assistir", async () => {
    const { media, w } = setup("live");
    const spy = vi.spyOn(media, "unwatch").mockImplementation(() => {});
    await w.get('button[aria-label="Fechar"]').trigger("click");
    expect(spy).toHaveBeenCalledWith("s1");
  });
});
