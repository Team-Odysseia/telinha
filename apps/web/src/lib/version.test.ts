import { describe, expect, it } from "vitest";
import { compareAppVersion, isAppOutdated, shouldOfferReload, versionProblems } from "./version";

const server = { protocol: 2, server: "abc1234", latestApp: "0.1.12" };

describe("compareAppVersion", () => {
  it("compara número a número, não como texto", () => {
    expect(compareAppVersion("0.1.10", "0.1.12")).toBe(-1);
    expect(compareAppVersion("0.1.12", "0.1.10")).toBe(1);
    expect(compareAppVersion("0.1.10", "0.1.9")).toBe(1);
    expect(compareAppVersion("0.2.0", "0.1.99")).toBe(1);
    expect(compareAppVersion("1.0.0", "0.9.9")).toBe(1);
    expect(compareAppVersion("0.1.12", "0.1.12")).toBe(0);
  });

  it("aceita v na frente e partes faltando", () => {
    expect(compareAppVersion("v0.1.12", "0.1.12")).toBe(0);
    expect(compareAppVersion("0.2", "0.2.0")).toBe(0);
  });

  it("versões que não são números não se comparam", () => {
    expect(compareAppVersion("dev", "0.1.12")).toBe(0);
    expect(compareAppVersion("0.1.12", "")).toBe(0);
  });
});

describe("isAppOutdated", () => {
  it("só quando a versão é menor que a última publicada", () => {
    expect(isAppOutdated("0.1.10", "0.1.12")).toBe(true);
    expect(isAppOutdated("0.1.12", "0.1.12")).toBe(false);
    expect(isAppOutdated("0.1.13", "0.1.12")).toBe(false);
  });

  it("dev nunca está desatualizado; última desconhecida também não acusa", () => {
    expect(isAppOutdated("dev", "0.1.12")).toBe(false);
    expect(isAppOutdated("0.1.10", "")).toBe(false);
  });
});

describe("versionProblems", () => {
  it("tudo alinhado: nenhum problema", () => {
    expect(versionProblems({ webProtocol: 2, server })).toEqual([]);
    expect(versionProblems({ webProtocol: 2, server, app: { version: "0.1.12", protocol: 2 } })).toEqual([]);
    expect(versionProblems({ webProtocol: 2, server, app: { version: "dev", protocol: 2 } })).toEqual([]);
  });

  it("sem resposta do servidor não acusa nada", () => {
    expect(versionProblems({ webProtocol: 2, server: null, app: { version: "0.0.1", protocol: 1 } })).toEqual([]);
  });

  it("site num protocolo mais antigo que o servidor", () => {
    expect(versionProblems({ webProtocol: 1, server })).toEqual([
      { kind: "web", message: "O site está desatualizado. Recarregue a página." },
    ]);
  });

  it("site mais novo que o servidor (deploys terminando em momentos diferentes)", () => {
    expect(versionProblems({ webProtocol: 3, server })).toEqual([
      { kind: "web", message: "O servidor ainda está sendo atualizado. Espere alguns minutos e recarregue a página." },
    ]);
  });

  it("app atrás da última versão", () => {
    expect(versionProblems({ webProtocol: 2, server, app: { version: "0.1.10", protocol: 2 } })).toEqual([
      { kind: "app", message: "O app está na 0.1.10; a atual é 0.1.12. Clique em Verificar atualizações no app." },
    ]);
  });

  it("app num protocolo diferente, mesmo sem saber a última versão", () => {
    const s = { ...server, latestApp: "" };
    expect(versionProblems({ webProtocol: 2, server: s, app: { version: "0.1.12", protocol: 3 } })).toEqual([
      { kind: "app", message: "O app (0.1.12) é incompatível com o servidor. Clique em Verificar atualizações no app." },
    ]);
  });

  it("app antigo, que não diz a versão nem o protocolo", () => {
    expect(versionProblems({ webProtocol: 2, server, app: {} })).toEqual([
      { kind: "app", message: "O app está numa versão antiga; a atual é 0.1.12. Feche e abra o app para ele se atualizar." },
    ]);
  });

  it("site e app com problema ao mesmo tempo", () => {
    const out = versionProblems({ webProtocol: 1, server, app: { version: "0.1.10", protocol: 2 } });
    expect(out.map((p) => p.kind)).toEqual(["web", "app"]);
  });
});

describe("shouldOfferReload", () => {
  it("avisa quando o build publicado é outro que o carregado", () => {
    expect(shouldOfferReload("b1", "b2")).toBe(true);
    expect(shouldOfferReload("b1", "b1")).toBe(false);
  });

  it("build desconhecido nunca avisa", () => {
    expect(shouldOfferReload(null, "b2")).toBe(false);
    expect(shouldOfferReload("b1", null)).toBe(false);
    expect(shouldOfferReload("b1", "")).toBe(false);
  });
});
