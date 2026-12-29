/// <reference types="vitest/config" />
import { createHash } from "node:crypto";
import { defineConfig, type Plugin } from "vite";
import vue from "@vitejs/plugin-vue";
import tailwindcss from "@tailwindcss/vite";

// Versão do site: commit curto do deploy na Vercel; "dev" fora dela.
const webVersion = process.env.VERCEL_GIT_COMMIT_SHA?.slice(0, 7) || "dev";

/**
 * Grava dist/version.json com a versão e um "build": hash dos nomes dos arquivos
 * gerados (que já levam o hash do conteúdo). O site aberto guarda o build da
 * primeira leitura e avisa quando ele muda; um merge que não mexe no site não
 * muda o build e não gera aviso.
 */
function versionFile(): Plugin {
  return {
    name: "telinha-version-file",
    apply: "build",
    generateBundle(_options, bundle) {
      const names = Object.keys(bundle).filter((n) => n !== "version.json").sort();
      const build = createHash("sha256").update(names.join("\n")).digest("hex").slice(0, 12);
      this.emitFile({ type: "asset", fileName: "version.json", source: JSON.stringify({ version: webVersion, build }) });
    },
  };
}

export default defineConfig({
  plugins: [vue(), tailwindcss(), versionFile()],
  define: { __WEB_VERSION__: JSON.stringify(webVersion) },
  server: { port: 5173, strictPort: true },
  test: {
    environment: "jsdom",
    include: ["src/**/*.test.ts"],
  },
});
