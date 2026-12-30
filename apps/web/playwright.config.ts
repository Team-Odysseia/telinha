import { defineConfig, devices } from "@playwright/test";

// E2E contra o backend real: Postgres do docker compose (`just db`) + servidor Go + Vite.
// E2E_WEB_PORT troca a porta do site quando a 5173 estiver ocupada.
const webPort = process.env.E2E_WEB_PORT ?? "5173";
const webUrl = `http://localhost:${webPort}`;

export default defineConfig({
  testDir: "./e2e",
  timeout: 60_000,
  fullyParallel: false,
  workers: 1,
  reporter: [["list"]],
  use: {
    baseURL: webUrl,
    trace: "retain-on-failure",
  },
  projects: [
    {
      name: "chromium",
      use: { ...devices["Desktop Chrome"], launchOptions: { args: ["--autoplay-policy=no-user-gesture-required"] } },
    },
    {
      name: "firefox",
      use: { ...devices["Desktop Firefox"], launchOptions: { firefoxUserPrefs: { "media.autoplay.default": 0 } } },
    },
  ],
  webServer: [
    {
      command: "go run ./cmd/telinha",
      cwd: "../server",
      url: "http://localhost:8080/healthz",
      reuseExistingServer: false,
      timeout: 120_000,
      env: {
        PORT: "8080",
        DATABASE_URL: "postgres://telinha:telinha@localhost:5432/telinha?sslmode=disable",
        ALLOWED_ORIGINS: webUrl,
        LOBBY_EMPTY_GRACE: "2s",
        // Tolerância de reconexão curta: fechar a página tira da sala em ~2 s.
        MEMBER_GRACE: "2s",
        LOBBY_CREATE_LIMIT: "1000",
        DEV_BROWSER_PUBLISH: "true",
        ADMIN_SECRET: "segredo-e2e",
      },
    },
    {
      command: `pnpm exec vite --port ${webPort} --strictPort`,
      url: webUrl,
      reuseExistingServer: false,
      timeout: 60_000,
      env: { VITE_API_URL: "http://localhost:8080", VITE_DEV_PUBLISH: "true" },
    },
  ],
});
