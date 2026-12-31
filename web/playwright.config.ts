import { defineConfig, devices } from "@playwright/test";
import path from "node:path";

// Run through scripts/e2e.ps1: it builds the Go binaries, recreates the e2e
// database, generates the template spreadsheet and builds the PWA first.
const raiz = path.resolve(import.meta.dirname, "..");
const e2e = process.env.E2E_DIR ?? path.join(raiz, "tmp", "e2e");
const bin = (n: string) => path.join(e2e, "bin", `${n}.exe`);
const WEB = "http://127.0.0.1:3100";
const FOTOS = "https://fotos.e2e.test";

const comum = {
  DATABASE_URL: process.env.DATABASE_URL ?? "postgres://postgres@localhost:55432/aipcell_e2e?sslmode=disable",
  JWT_SECRET: process.env.JWT_SECRET ?? "e2e-segredo-de-teste-com-mais-de-32-bytes-0123456789",
  SPREADSHEET_MODE: "local",
  SHEET_PATH: path.join(e2e, "planilha.xlsx"),
};

export default defineConfig({
  testDir: "./e2e",
  timeout: 60_000,
  expect: { timeout: 15_000 },
  fullyParallel: false,
  workers: 1,
  retries: 0,
  reporter: [["list"], ["html", { open: "never" }]],
  use: {
    baseURL: WEB,
    trace: "retain-on-failure",
    screenshot: "only-on-failure",
    locale: "pt-BR",
    timezoneId: "America/Sao_Paulo",
    serviceWorkers: "block",
  },
  projects: [
    { name: "mobile-chromium", use: { ...devices["Pixel 5"] } },
    { name: "desktop-chromium", use: { ...devices["Desktop Chrome"], viewport: { width: 1280, height: 800 } } },
  ],
  webServer: [
    {
      command: `"${bin("api")}"`,
      url: "http://127.0.0.1:18080/health",
      reuseExistingServer: false,
      timeout: 60_000,
      env: {
        ...comum,
        API_HOST: "127.0.0.1",
        PORT: "18080",
        DEV_MODE: "true",
        CORS_ALLOWED_ORIGINS: WEB,
        ALLOWED_BLOB_HOSTS: "fotos.e2e.test",
        LOCAL_UPLOAD_DIR: path.join(e2e, "uploads"),
        // the PUT goes through the PWA origin (Next rewrite): no CORS in the browser
        LOCAL_UPLOAD_BASE_URL: `${WEB}/api/v1/local-uploads`,
        PHOTO_PUBLIC_BASE_URL: FOTOS,
        RATE_LIMIT_PER_MINUTE: "6000",
        CRON_SECRET: "e2e-cron-secret-com-mais-de-32-bytes-000000",
      },
    },
    {
      command: `"${bin("worker")}"`,
      // the worker has no port: wait for its startup log line
      wait: { stderr: /worker_no_ar/ },
      timeout: 60_000,
      env: { ...comum, WORKER_POLL_INTERVAL: "500ms", WORKER_BATCH: "10" },
    },
    {
      command: `"${path.join(raiz, "qr-service", ".venv", "Scripts", "python.exe")}" -m uvicorn app.main:criar_app_do_ambiente --factory --host 127.0.0.1 --port 18090`,
      cwd: path.join(raiz, "qr-service"),
      url: "http://127.0.0.1:18090/health",
      reuseExistingServer: false,
      timeout: 60_000,
      env: {
        JWT_SECRET: comum.JWT_SECRET,
        CORS_ALLOWED_ORIGINS: WEB,
        ALLOWED_BLOB_HOSTS: "fotos.e2e.test",
        QR_RATE_LIMIT_PER_MINUTE: "6000",
      },
    },
    {
      command: "npx next start -p 3100 -H 127.0.0.1",
      url: `${WEB}/`,
      reuseExistingServer: false,
      timeout: 120_000,
      env: {
        NEXT_DIST_DIR: ".next-e2e",
        API_PROXY_TARGET: "http://127.0.0.1:18080",
        QR_PROXY_TARGET: "http://127.0.0.1:18090",
        JWT_SECRET: comum.JWT_SECRET,
        NEXT_TELEMETRY_DISABLED: "1",
      },
    },
  ],
});
