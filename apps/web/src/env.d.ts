/// <reference types="vite/client" />
declare module "*.vue" {
  import type { DefineComponent } from "vue";
  const component: DefineComponent<object, object, unknown>;
  export default component;
}
interface ImportMetaEnv {
  readonly VITE_API_URL: string;
  readonly VITE_DEV_PUBLISH?: string;
}
/** Versão do build do site: commit curto (VERCEL_GIT_COMMIT_SHA) ou "dev". Definida no vite.config.ts. */
declare const __WEB_VERSION__: string;
