// web/'s legacy redirects on the packaged site: a retired route a bookmark may
// hold lands on today's page with its query, and /upload opens the upload
// dialog on the wall (web/'s Manage).
import { expect, test } from "../fixtures/test";
import { LoginPage } from "../pages/login.page";

test("retired routes redirect where web/ sends them", async ({ page, workspace }) => {
  await page.goto("/");
  await new LoginPage(page).signIn(workspace.username, workspace.password);
  await expect(page.getByRole("navigation", { name: "Main" })).toBeVisible();

  await page.goto("/collections?probe=1");
  await expect(page).toHaveURL(/\/collections\/albums\?probe=1$/);
  await page.goto("/lumilio");
  await expect(page).toHaveURL(/\/collections\/pinboard$/);
  await page.goto("/server-monitor?tab=jobs");
  await expect(page).toHaveURL(/\/settings\/processing$/);
  await page.goto("/upload");
  await expect(page).toHaveURL(/\/$|\/assets$/);
  await expect(page.getByRole("dialog", { name: "Upload" })).toBeVisible();
});
