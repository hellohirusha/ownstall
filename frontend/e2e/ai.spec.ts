import { expect, test, Page } from "@playwright/test";

async function mockAI(page: Page, options: { disabled?: boolean; error?: string; overviewError?: boolean; } = {}) {
  await page.addInitScript(() => {
    localStorage.setItem("access_token", "test-session");
    localStorage.setItem("user", JSON.stringify({ id: "owner", email: "owner@example.test", role: "owner" }));
  });
  await page.route("**/query", async (route) => {
    const { operationName } = route.request().postDataJSON();
    let data: object;
    if (operationName === "MyStoreStatus") {
      data = { myStore: { id: "store", name: "Test stall", subdomain: "test", status: "approved", reviewNote: null, canPublishProducts: true, canAcceptOrders: true } };
    } else if (operationName === "GetAIOverview" && !options.overviewError) {
      data = {
        aiStats: {
          enabled: !options.disabled, model: "openai/gpt-oss-120b", totalRequests: 4, costUsd: 0.004, costLimitUsd: 10, circuitBreakerOpen: false,
          copyGen: { generated: 2, autoPublished: 0, avgQualityScore: 0.9 },
          autoReply: { drafted: 1, autoSent: 0, avgConfidence: 0.95, ticketsMissingDraft: 2, deflectionRate: 0 },
          recommendations: { indexed: 5, missing: 2 },
        }, productsMissingCopy: [{ id: "product", name: "Cotton T-Shirt" }],
      };
    } else if (operationName === "GenerateProductCopy" && !options.error) {
      data = { generateProductCopy: ["professional", "casual"].map((toneLabel) => ({ body: "Cotton comfort for everyday wear.", qualityScore: 0.95, toneLabel, wordCount: 5, willAutoPublish: false })) };
    } else {
      await route.fulfill({ json: { errors: [{ message: options.error ?? "Overview unavailable" }] } });
      return;
    }
    await route.fulfill({ json: { data } });
  });
  await page.goto("/admin/ai");
}

async function selectProduct(page: Page) {
  await expect(page.getByRole("option", { name: "Cotton T-Shirt" })).toBeAttached();
  await page.getByRole("combobox").selectOption("product");
}

test("shows actual partial variant count and leaves high scores for review", async ({ page }) => {
  await mockAI(page);
  await selectProduct(page);
  await page.getByRole("button", { name: "Generate up to 3 variants" }).click();
  await expect(page.getByText("Generated 2 variants - ready for review")).toBeVisible();
  await expect(page.getByText("Auto-published", { exact: true })).toHaveCount(0);
  await expect(page.getByText("Draft only", { exact: true })).toHaveCount(2);
  await expect(page.getByText("Estimated usage value", { exact: true })).toBeVisible();
  await page.screenshot({ path: "test-results/ai-desktop.png", fullPage: true });
});

test("disabled remote AI leaves local recommendations available", async ({ page }) => {
  await mockAI(page, { disabled: true });
  await selectProduct(page);
  await expect(page.getByRole("button", { name: "Generate up to 3 variants" })).toBeDisabled();
  await expect(page.getByRole("button", { name: "Generate drafts now" })).toBeDisabled();
  await expect(page.getByRole("button", { name: "Index all products" })).toBeEnabled();
});

test("unavailable overview blocks remote calls", async ({ page }) => {
  await mockAI(page, { overviewError: true });
  await expect(page.getByRole("button", { name: "Generate drafts now" })).toBeDisabled();
  await expect(page.getByText("AI status is unavailable")).toBeVisible();
});

test("quota errors explain when to try again", async ({ page }) => {
  await mockAI(page, { error: "ai: quota unavailable; try again later" });
  await selectProduct(page);
  await page.getByRole("button", { name: "Generate up to 3 variants" }).click();
  await expect(page.getByText("AI quota is temporarily unavailable. Please try again later.")).toBeVisible();
});

test("mobile dashboard fits the viewport", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await mockAI(page);
  await selectProduct(page);
  await page.getByRole("button", { name: "Generate up to 3 variants" }).click();
  await expect(page.getByText("Draft only", { exact: true })).toHaveCount(2);
  await expect(page.getByRole("link", { name: "AI", exact: true })).toBeAttached();
  await page.getByRole("navigation").evaluate((nav) => { nav.scrollLeft = nav.scrollWidth; });
  await expect(page.getByRole("link", { name: "AI", exact: true })).toBeInViewport();
  await expect(page.getByText("Generated 2 variants - ready for review")).toBeHidden({ timeout: 7000 });
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);
  await page.screenshot({ path: "test-results/ai-mobile.png", fullPage: true });
});
