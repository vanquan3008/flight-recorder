import { defineConfig } from "@playwright/test";

export default defineConfig({
  testDir: "./e2e",
  timeout: 30_000,
  expect: {
    timeout: 10_000,
  },
  use: {
    screenshot: "only-on-failure",
    baseURL: process.env.TRACEPILOT_E2E_BASE_URL || "http://127.0.0.1:4173",
    viewport: { width: 1440, height: 900 },
  },
});
