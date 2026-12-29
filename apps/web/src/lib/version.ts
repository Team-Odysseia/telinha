import type { VersionInfo } from "@telinha/protocol";

/** Versão deste build do site (commit curto na Vercel, "dev" no resto). */
export const WEB_VERSION: string = typeof __WEB_VERSION__ === "string" ? __WEB_VERSION__ : "dev";

function parse(v: string): number[] | null {
  const parts = v.trim().replace(/^v/, "").split(".");
  if (!v.trim() || parts.some((p) => !/^\d+$/.test(p))) return null;
  return parts.map(Number);
}

/**
 * Compara versões do app no formato 0.1.N, número a número (0.1.10 > 0.1.9).
 * Devolve -1, 0 ou 1; versões que não são números ("dev", vazio) dão 0.
 */
export function compareAppVersion(a: string, b: string): -1 | 0 | 1 {
  const x = parse(a);
  const y = parse(b);
  if (!x || !y) return 0;
  for (let i = 0; i < Math.max(x.length, y.length); i++) {
    const d = (x[i] ?? 0) - (y[i] ?? 0);
    if (d) return d < 0 ? -1 : 1;
  }
  return 0;
}

/** O app está atrás da última versão publicada? ("dev" e última desconhecida: não.) */
export function isAppOutdated(version: string, latest: string): boolean {
  return compareAppVersion(version, latest) < 0;
}

export interface VersionProblem {
  kind: "web" | "app";
  message: string;
}

/**
 * Problemas de alinhamento entre site, servidor e app. "Alinhado" é: os três
 * no mesmo protocolo e o app na última versão publicada.
 */
export function versionProblems(input: {
  webProtocol: number;
  server: VersionInfo | null;
  app?: { version?: string; protocol?: number } | null;
}): VersionProblem[] {
  const { webProtocol, server, app } = input;
  if (!server) return [];
  const out: VersionProblem[] = [];
  if (webProtocol < server.protocol) {
    out.push({ kind: "web", message: "O site está desatualizado. Recarregue a página." });
  } else if (webProtocol > server.protocol) {
    // O site novo chegou antes do servidor novo (a Vercel e o Railway terminam em momentos diferentes).
    out.push({ kind: "web", message: "O servidor ainda está sendo atualizado. Espere alguns minutos e recarregue a página." });
  }
  if (app) {
    const latest = server.latestApp;
    if (!app.version || !app.protocol) {
      // Apps de antes do protocolo 2 não dizem a versão; só se atualizam sozinhos.
      out.push({
        kind: "app",
        message: `O app está numa versão antiga${latest ? `; a atual é ${latest}` : ""}. Feche e abra o app para ele se atualizar.`,
      });
    } else if (isAppOutdated(app.version, latest)) {
      out.push({
        kind: "app",
        message: `O app está na ${app.version}; a atual é ${latest}. Clique em Verificar atualizações no app.`,
      });
    } else if (app.protocol !== server.protocol) {
      out.push({
        kind: "app",
        message: `O app (${app.version}) é incompatível com o servidor. Clique em Verificar atualizações no app.`,
      });
    }
  }
  return out;
}

/**
 * Há um deploy novo do site? Compara o build carregado (o que o version.json
 * dizia quando a página abriu) com o publicado agora. O build é um hash dos
 * arquivos gerados: um merge que não muda o site não gera aviso.
 */
export function shouldOfferReload(loaded: string | null | undefined, deployed: string | null | undefined): boolean {
  if (!loaded || !deployed) return false;
  return loaded !== deployed;
}
