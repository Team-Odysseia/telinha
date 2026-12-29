import { describe, expect, it, vi } from "vitest";
import { mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import StreamStage from "./StreamStage.vue";
import { useRoomStore } from "../stores/room";
import { useMediaStore } from "../stores/media";

const A = { id: "a", nickname: "ana", isOwner: true, canShare: true, joinedAt: "2026-12-21T10:00:00Z" };
const B = { id: "b", nickname: "bia", isOwner: false, canShare: true, joinedAt: "2026-12-21T10:01:00Z" };
const JPEG = "data:image/jpeg;base64,AAAA";

function setup(owner: string, preview?: string) {
  const pinia = createPinia();
  setActivePinia(pinia);
  const room = useRoomStore();
  room.you = "a";
  room.members = [A, B];
  const media = useMediaStore();
  media.streams = { s1: { id: "s1", memberId: owner, hasAudio: true, viewers: 2, startedAt: "2026-12-21T10:05:00Z" } };
  if (preview) media.previews = { s1: preview };
  const w = mount(StreamStage, { global: { plugins: [pinia], stubs: { StreamTile: true } } });
  return { media, w };
}

describe("StreamStage", () => {
  it("sem transmissão mostra o vazio", () => {
    setActivePinia(createPinia());
    const w = mount(StreamStage);
    expect(w.text()).toContain("Ninguém transmitindo ainda");
    expect(w.find("[data-stream-button]").exists()).toBe(false);
  });

  it("quem assiste vê o card com a prévia borrada; clicar assiste", async () => {
    const { media, w } = setup("b", JPEG);
    const card = w.get("[data-stream-button]");
    expect(card.element.tagName).toBe("BUTTON");
    const img = card.get("img");
    expect(img.attributes("src")).toBe(JPEG);
    expect(img.classes()).toEqual(expect.arrayContaining(["blur-md", "scale-110"]));
    expect(card.classes()).toContain("overflow-hidden");
    expect(card.text()).toContain("▶ Assistir");
    expect(card.text()).toContain("bia");
    expect(card.text()).toContain("👁 2");
    const spy = vi.spyOn(media, "watch").mockImplementation(() => {});
    await card.trigger("click");
    expect(spy).toHaveBeenCalledWith("s1");
  });

  it("sem prévia ainda, o card aparece com fundo neutro e o mesmo texto", () => {
    const { w } = setup("b");
    const card = w.get("[data-stream-button]");
    expect(card.find("img").exists()).toBe(false);
    expect(card.text()).toContain("▶ Assistir");
    expect(card.text()).toContain("bia");
  });

  it("o dono vê a própria prévia nítida, sem clique", () => {
    const { w } = setup("a", JPEG);
    expect(w.find("[data-stream-button]").exists()).toBe(false);
    expect(w.text()).toContain("Você está transmitindo");
    const img = w.get("[data-own-preview] img");
    expect(img.attributes("src")).toBe(JPEG);
    expect(img.classes()).not.toContain("blur-md");
    expect(w.find("button").exists()).toBe(false);
  });

  it("assistindo, mostra o player no lugar do card", () => {
    const { media, w } = setup("b", JPEG);
    media.watching = { s1: { phase: "live", layer: "high", forcedLow: false, stream: null } };
    return w.vm.$nextTick().then(() => {
      expect(w.find("[data-stream-button]").exists()).toBe(false);
      expect(w.findComponent({ name: "StreamTile" }).exists()).toBe(true);
    });
  });
});
