import { describe, expect, it } from "vitest";
import { parseInviteCode } from "./invite";

describe("parseInviteCode", () => {
  it("aceita o código puro", () => {
    expect(parseInviteCode("K7QM4TX2")).toBe("K7QM4TX2");
  });

  it("aceita minúsculas, espaços e hífens", () => {
    expect(parseInviteCode("  k7qm-4tx2 ")).toBe("K7QM4TX2");
    expect(parseInviteCode("k7qm 4tx2")).toBe("K7QM4TX2");
  });

  it("aceita um link de convite", () => {
    expect(parseInviteCode("https://telinha.app/l/K7QM4TX2")).toBe("K7QM4TX2");
    expect(parseInviteCode("http://localhost:5173/l/k7qm4tx2?x=1#y")).toBe("K7QM4TX2");
    expect(parseInviteCode("telinha.app/l/K7QM4TX2/")).toBe("K7QM4TX2");
  });

  it("recusa tamanho ou caracteres fora do alfabeto", () => {
    expect(parseInviteCode("")).toBeNull();
    expect(parseInviteCode("K7QM4TX")).toBeNull();
    expect(parseInviteCode("K7QM4TX22")).toBeNull();
    expect(parseInviteCode("K7QM4TX0")).toBeNull(); // 0 não existe
    expect(parseInviteCode("K7QM4TXI")).toBeNull(); // I não existe
    expect(parseInviteCode("K7QM4TX1")).toBeNull(); // 1 não existe
    expect(parseInviteCode("https://telinha.app/l/")).toBeNull();
    expect(parseInviteCode("https://telinha.app/baixar")).toBeNull();
  });
});
