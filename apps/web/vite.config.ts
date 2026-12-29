/// <reference types="vitest/config" />
import { defineConfig, type Plugin } from "vite";
import vue from "@vitejs/plugin-vue";
import tailwindcss from "@tailwindcss/vite";

// Versão do site: commit curto do deploy na Vercel; "dev" fora dela.
const webVersion = process.env.VERCEL_GIT_COMMIT_SHA?.slice(0, 7) || "dev";

/** Grava dist/version.json: o site aberto compara com a própria versão para avisar de deploy novo. */
function versionFile(): Plugin {
  return {
    name: "telinha-version-file",
    apply: "build",
    generateBundle() {
      this.emitFile({ type: "asset", fileName: "version.json", source: JSON.stringify({ version: webVersion }) });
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
