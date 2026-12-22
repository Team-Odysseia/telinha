import { defineConfig, devices } from "@playwright/test";

// E2E contra o backend real: Postgres do docker compose (`just db`) + servidor Go + Vite.
export default defineConfig({
  testDir: "./e2e",
  timeout: 60_000,
  fullyParallel: false,
  workers: 1,
  reporter: [["list"]],
  use: {
    baseURL: "http://localhost:5173",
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
        ALLOWED_ORIGINS: "http://localhost:5173",
        LOBBY_EMPTY_GRACE: "2s",
        LOBBY_CREATE_LIMIT: "1000",
        DEV_BROWSER_PUBLISH: "true",
        ADMIN_SECRET: "segredo-e2e",
      },
    },
    {
      command: "pnpm exec vite --port 5173 --strictPort",
      url: "http://localhost:5173",
      reuseExistingServer: false,
      timeout: 60_000,
      env: { VITE_API_URL: "http://localhost:8080", VITE_DEV_PUBLISH: "true" },
    },
  ],
});
