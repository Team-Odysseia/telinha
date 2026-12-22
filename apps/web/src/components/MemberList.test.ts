import { beforeEach, describe, expect, it, vi } from "vitest";
import { mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { nextTick } from "vue";
import MemberList from "./MemberList.vue";
import { useRoomStore } from "../stores/room";
import { useMediaStore } from "../stores/media";

const A = { id: "a", nickname: "ana", isOwner: true, canShare: true, joinedAt: "2026-12-21T10:00:00Z" };
const B = { id: "b", nickname: "bia", isOwner: false, canShare: true, joinedAt: "2026-12-21T10:01:00Z", suspectedEvader: true };

function setup(you: string) {
  const pinia = createPinia();
  setActivePinia(pinia);
  const s = useRoomStore();
  s.you = you;
  s.members = [A, B];
  s.lobby = { code: "X", name: "S", hasPassword: false, sharePolicy: "everyone", maxMembers: 15 };
  const w = mount(MemberList, { global: { plugins: [pinia] }, attachTo: document.body });
  return { s, w };
}

async function rightClick(w: ReturnType<typeof mount>, id: string) {
  await w.get(`[data-member="${id}"]`).trigger("contextmenu", { clientX: 10, clientY: 10 });
  await nextTick();
}

describe("MemberList", () => {
  beforeEach(() => {
    document.body.innerHTML = "";
  });

  it("dono vê o selo de suspeito e expulsa pelo menu", async () => {
    const { s, w } = setup("a");
    const kick = vi.spyOn(s, "kick").mockImplementation(() => {});
    expect(w.get('[data-member="b"]').text()).toContain("possível ban evadido");
    await rightClick(w, "b");
    const item = [...document.querySelectorAll("[role=menuitem]")].find((el) => el.textContent?.includes("Expulsar"));
    expect(item).toBeTruthy();
    (item as HTMLElement).click();
    await nextTick();
    expect(kick).toHaveBeenCalledWith("b");
    w.unmount();
  });

  it("dono não abre menu na própria linha", async () => {
    const { w } = setup("a");
    await rightClick(w, "a");
    expect(document.querySelectorAll("[role=menuitem]")).toHaveLength(0);
    w.unmount();
  });

  it("quem não é dono não abre menu", async () => {
    const { w } = setup("b");
    await rightClick(w, "a");
    expect(document.querySelectorAll("[role=menuitem]")).toHaveLength(0);
    w.unmount();
  });

  describe("transmissões", () => {
    function withStream(you: string) {
      const r = setup(you);
      const media = useMediaStore();
      media.streams = { s1: { id: "s1", memberId: "b", hasAudio: false, viewers: 2, startedAt: "2026-12-21T10:05:00Z" } };
      return { ...r, media };
    }

    it("quem transmite aparece com 🔴 e o número de espectadores", async () => {
      const { w } = withStream("a");
      await nextTick();
      const row = w.get('[data-member="b"]');
      expect(row.text()).toContain("🔴");
      expect(row.get("[data-viewers]").text()).toContain("👁 2");
      expect(w.get('[data-member="a"]').text()).not.toContain("🔴");
      w.unmount();
    });

    it("clicar em quem transmite começa a assistir", async () => {
      const { media, w } = withStream("a");
      const spy = vi.spyOn(media, "watch").mockImplementation(() => {});
      await nextTick();
      await w.get('[data-member="b"]').trigger("click");
      expect(spy).toHaveBeenCalledWith("s1");
      w.unmount();
    });

    it("dono pode encerrar a transmissão pelo menu", async () => {
      const { media, w } = withStream("a");
      const spy = vi.spyOn(media, "endStream").mockImplementation(() => {});
      await nextTick();
      await rightClick(w, "b");
      const item = [...document.querySelectorAll("[role=menuitem]")].find((el) => el.textContent?.includes("Encerrar transmissão"));
      expect(item).toBeTruthy();
      (item as HTMLElement).click();
      await nextTick();
      expect(spy).toHaveBeenCalledWith("b");
      w.unmount();
    });
  });
});
