import { describe, expect, it } from "vitest";
import { mount } from "@vue/test-utils";
import JoinForm from "./JoinForm.vue";

describe("JoinForm", () => {
  it("não envia nickname inválido e mostra o erro", async () => {
    const w = mount(JoinForm, { props: { mode: "nickname" } });
    await w.get('input[name="nickname"]').setValue("   ");
    await w.get("form").trigger("submit");
    expect(w.emitted("submit")).toBeUndefined();
    expect(w.text()).toContain("Escolha um nickname.");
  });

  it("envia o nickname válido", async () => {
    const w = mount(JoinForm, { props: { mode: "nickname" } });
    await w.get('input[name="nickname"]').setValue("ana");
    await w.get("form").trigger("submit");
    expect(w.emitted("submit")?.[0]).toEqual([{ nickname: "ana" }]);
  });

  it("modo senha envia a senha e mantém o valor depois de um erro", async () => {
    const w = mount(JoinForm, { props: { mode: "password", initialNickname: "ana" } });
    await w.get('input[name="password"]').setValue("errada");
    await w.get("form").trigger("submit");
    expect(w.emitted("submit")?.[0]).toEqual([{ nickname: "ana", password: "errada" }]);
    await w.setProps({ error: "Senha incorreta." });
    expect(w.text()).toContain("Senha incorreta.");
    expect((w.get('input[name="password"]').element as HTMLInputElement).value).toBe("errada");
  });
});
