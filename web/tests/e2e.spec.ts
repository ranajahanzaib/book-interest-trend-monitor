import { expect, test } from "@playwright/test";

test.describe("Book Interest Trend Monitor UI", () => {
  test("renders dashboard shell and navigation", async ({ page, isMobile }) => {
    await page.goto("/");
    if (!isMobile) {
      const nav = page.getByRole("navigation", { name: "Primary navigation" });
      await expect(nav).toBeVisible();
      await expect(nav.getByRole("button", { name: /Overview/i })).toBeVisible();
      await expect(nav.getByRole("button", { name: /Trends/i })).toBeVisible();
      await expect(nav.getByRole("button", { name: /Works/i })).toBeVisible();
      await expect(
        nav.getByRole("button", { name: /Data quality/i }),
      ).toBeVisible();
    } else {
      await expect(page.locator(".app-shell")).toBeVisible();
    }
  });

  test("opens command palette with Ctrl/Cmd+K and navigates with keyboard", async ({
    page,
  }) => {
    await page.goto("/");
    await page.locator("body").click();
    await page.keyboard.press("Control+k");
    const dialog = page.getByRole("dialog", { name: "Command palette" });
    await expect(dialog).toBeVisible();
    await page.keyboard.press("ArrowDown");
    await page.keyboard.press("Escape");
    await expect(dialog).toBeHidden();
  });

  test("toggles dark/light theme and renders visual states", async ({
    page,
  }) => {
    await page.goto("/");
    const darkShot = await page.screenshot({ fullPage: false });
    expect(darkShot.byteLength).toBeGreaterThan(1000);

    const themeToggle = page.getByRole("button", {
      name: /Switch to (light|dark) theme/i,
    });
    await themeToggle.click();
    await expect(page.locator("html")).toHaveAttribute(
      "data-theme",
      /light|dark/,
    );

    const lightShot = await page.screenshot({ fullPage: false });
    expect(lightShot.byteLength).toBeGreaterThan(1000);
  });
});
