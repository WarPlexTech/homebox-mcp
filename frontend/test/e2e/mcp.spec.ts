import { expect, test } from "@playwright/test";

test("MCP access is opt-in and the secret is shown once", async ({ page }) => {
  const status = await page.request.get("/api/v1/status");
  const config = await status.json();
  test.skip(config.demo || !config.allowRegistration, "Requires private accounts and registration");

  const email = `mcp-${Date.now()}@example.com`;
  const password = "HomeBox-Test-Password-948!";
  const registration = await page.request.post("/api/v1/users/register", {
    data: { name: "MCP tester", email, password, token: "" },
  });
  expect(registration.status()).toBe(204);
  await page.goto("/");
  await page.fill("input[type='text']", email);
  await page.fill("input[type='password']", password);
  await page.click("button[type='submit']");
  await expect(page).toHaveURL("/home");
  await page.goto("/profile");
  await page.getByRole("button", { name: "Enable MCP" }).click();
  await expect(page.getByText(/\/api\/v1\/mcp$/)).toBeVisible();
  const form = page.locator("form").filter({ hasText: "Create token" });
  await form.getByLabel("Name", { exact: true }).fill("Camera");
  await form.getByText("Upload and edit attachments").click();
  await form.getByRole("button", { name: "Create token" }).click();
  const secret = page.locator("code").filter({ hasText: /^hbmcp_/ });
  await expect(secret).toBeVisible();
  await page.reload();
  const card = page.locator("article").filter({ hasText: "Camera" });
  await expect(card).toContainText("Upload and edit attachments");
  await expect(secret).toHaveCount(0);
  await card.getByRole("button", { name: "Revoke" }).click();
  await page.getByRole("alertdialog").getByRole("button", { name: "Confirm" }).click();
  await expect(card).toHaveCount(0);
  await page.getByRole("button", { name: "Disable MCP" }).click();
  await expect(page.getByRole("button", { name: "Enable MCP" })).toBeVisible();
});
