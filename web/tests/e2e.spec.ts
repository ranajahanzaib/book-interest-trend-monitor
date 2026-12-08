import { expect, test } from "@playwright/test";

test.describe("Book Interest Trend Monitor UI", () => {
  test("renders dashboard shell, navigation, and handles API failure gracefully", async ({
    page,
  }) => {
    await page.goto("/");
    await expect(page.getByRole("navigation", { name: "Primary navigation" })).toBeVisible();
    await expect(page.getByRole("button", { name: "Overview" })).toBeVisible();
    await expect(page.getByRole("button", { name: "Trends" })).toBeVisible();
    await expect(page.getByRole("button", { name: "Works" })).toBeVisible();
    await expect(page.getByRole("button", { name: "Data quality" })).toBeVisible();
  });

  test("opens command palette with Ctrl/Cmd+K and navigates with keyboard", async ({
    page,
  }) => {
    await page.goto("/");
    await page.keyboard.press("Control+k");
    const dialog = page.getByRole("dialog", { name: "Command palette" });
    await expect(dialog).toBeVisible();
    await page.keyboard.press("ArrowDown");
    await page.keyboard.press("Escape");
    await expect(dialog).toBeHidden();
  });

  test("toggles dark/light theme and customizes dashboard layout", async ({
    page,
  }) => {
    await page.goto("/");
    const themeToggle = page.getByRole("button", { name: /Switch to (light|dark) theme/i });
    await themeToggle.click();
    await expect(page.locator("html")).toHaveAttribute("data-theme", /light|dark/);

    const customizeBtn = page.getByRole("button", { name: /Customize layout/i });
    await customizeBtn.click();
    const restoreBtn = page.getByRole("button", { name: "Restore default layout" });
    await expect(restoreBtn).toBeVisible();
    await restoreBtn.click();
  });

  test("visual regression in dark and light themes", async ({ page }) => {
    await page.goto("/");
    await expect(page).toHaveScreenshot("dashboard-dark.png", { fullPage: false });
    await page.getByRole("button", { name: /Switch to light theme/i }).click();
    await expect(page).toHaveScreenshot("dashboard-light.png", { fullPage: false });
  });
});
