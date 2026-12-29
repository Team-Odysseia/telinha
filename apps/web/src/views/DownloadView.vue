<script setup lang="ts">
import { detectOS, WINDOWS_INSTALLER_URL } from "../lib/download";

const os = detectOS(navigator.userAgent);
</script>

<template>
  <main class="flex min-h-full flex-col items-center justify-center gap-8 p-6">
    <header class="text-center">
      <RouterLink to="/" class="text-5xl font-black tracking-tight"><span class="text-accent">tel</span>inha</RouterLink>
      <p class="mt-2 text-muted">O app transmite a sua tela. Para assistir, basta o navegador.</p>
    </header>

    <section class="flex w-full max-w-lg flex-col gap-5 rounded-2xl bg-panel p-6 shadow-xl">
      <div class="flex flex-col gap-3">
        <h1 class="text-lg font-semibold">Windows 10 ou 11</h1>
        <a
          :href="WINDOWS_INSTALLER_URL"
          data-test="download-windows"
          class="self-start rounded-lg bg-accent px-5 py-2.5 font-semibold text-bg hover:bg-accent-2"
        >
          Baixar o Telinha para Windows
        </a>
        <ol class="flex list-decimal flex-col gap-1.5 pl-5 text-sm text-muted">
          <li>Abra o <span class="font-mono text-text">Telinha-setup.exe</span>.</li>
          <li>
            O Windows vai avisar que o app não é reconhecido (ele não tem assinatura paga). Clique em
            <strong class="text-text">Mais informações</strong> e depois em <strong class="text-text">Executar assim mesmo</strong>.
          </li>
          <li>Depois de instalado, o app fica na bandeja (perto do relógio) e se atualiza sozinho.</li>
          <li>Na sala, pelo navegador, clique em <strong class="text-text">Transmitir</strong> e depois em "Abrir no app".</li>
        </ol>
      </div>

      <p v-if="os === 'mac'" class="rounded-lg bg-panel-2 p-3 text-sm text-muted">
        Ainda não há versão para Mac. Você pode assistir a qualquer transmissão por este navegador.
      </p>
      <p v-else-if="os === 'other'" class="rounded-lg bg-panel-2 p-3 text-sm text-muted">
        O app existe só para Windows por enquanto. Para assistir, este navegador basta.
      </p>
    </section>
  </main>
</template>
