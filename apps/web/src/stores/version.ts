import { computed, ref } from "vue";
import { defineStore } from "pinia";
import { ProtocolVersion, type VersionInfo } from "@telinha/protocol";
import { getVersion } from "../lib/api";
import { shouldOfferReload, versionProblems, WEB_VERSION } from "../lib/version";
import { useRoomStore } from "./room";

const CHECK_EVERY_MS = 5 * 60_000;

/** Lê o build do version.json do deploy atual (null: não deu para saber). */
async function deployedBuild(): Promise<string | null> {
  try {
    const res = await fetch("/version.json", { cache: "no-store" });
    if (!res.ok) return null;
    const body = (await res.json()) as { build?: unknown };
    return typeof body.build === "string" && body.build ? body.build : null;
  } catch {
    return null;
  }
}

/** Versões do site, do servidor e do app pareado; avisos de desalinhamento e de deploy novo. */
export const useVersionStore = defineStore("version", () => {
  const web = WEB_VERSION;
  const server = ref<VersionInfo | null>(null);
  const deployed = ref<string | null>(null);
  // Build desta página: o primeiro que o version.json informou.
  const loaded = ref<string | null>(null);
  const dismissedUpdate = ref(false);
  let started = false;

  const updateAvailable = computed(() => !dismissedUpdate.value && shouldOfferReload(loaded.value, deployed.value));

  const problems = computed(() => {
    const room = useRoomStore();
    return versionProblems({
      webProtocol: ProtocolVersion,
      server: server.value,
      app: room.appOnline ? { version: room.appVersion ?? undefined, protocol: room.appProtocol ?? undefined } : null,
    });
  });

  async function check() {
    const [info, dep] = await Promise.all([
      getVersion().catch(() => null),
      web === "dev" ? Promise.resolve(null) : deployedBuild(),
    ]);
    if (info) server.value = info;
    if (dep) {
      loaded.value ??= dep;
      // O aviso dispensado volta na próxima checagem.
      dismissedUpdate.value = false;
      deployed.value = dep;
    }
  }

  /** Checa ao abrir, a cada 5 min e quando a aba volta a ficar visível. */
  function start() {
    if (started) return;
    started = true;
    void check();
    setInterval(() => void check(), CHECK_EVERY_MS);
    document.addEventListener("visibilitychange", () => {
      if (document.visibilityState === "visible") void check();
    });
  }

  return {
    web, server, deployed, updateAvailable, problems, check, start,
    dismissUpdate: () => (dismissedUpdate.value = true),
    reload: () => location.reload(),
  };
});
