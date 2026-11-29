import { defineConfig } from "@playwright/test";
import base from "./playwright.config";

// Browser regression suite with mocked GraphQL; no database or AI calls.
export default defineConfig({
  ...base,
  globalSetup: undefined,
  testMatch: "ai.spec.ts",
  projects: [{ name: "chromium", use: { ...base.projects?.[0]?.use, channel: process.env.E2E_BROWSER_CHANNEL } }],
});
