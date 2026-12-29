import { expect, test } from "@playwright/test";
import { LEGAL_PAGES } from "../../lib/legal-pages";
import { PLANS, planFeatures, rupees } from "../../lib/plans";

const hosted = process.env.PORTR_HOSTED_SITE === "true";
const legal = hosted || process.env.PORTR_LEGAL_PAGES === "true";
const signup = "https://app.portr.dev/signup";

test.describe("before launch", () => {
  test.skip(hosted, "built with PORTR_HOSTED_SITE");

  test("nothing offers signup or pricing", async ({ page, request }) => {
    await page.goto("/");
    await expect(page.locator(".portr-landing")).toBeVisible();
    await expect(page.locator('a[href*="app.portr.dev"]')).toHaveCount(0);
    await expect(page.locator('a[href*="pricing"]')).toHaveCount(0);

    expect((await request.get("/pricing.html")).status()).toBe(404);
    const sitemap = await request.get("/sitemap.xml");
    expect(await sitemap.text()).not.toContain("/pricing");
  });
});

test("legal pages are published only when asked for", async ({
  page,
  request,
}) => {
  const sitemap = await (await request.get("/sitemap.xml")).text();
  for (const [, path] of LEGAL_PAGES) {
    const response = await request.get(`${path}.html`);
    expect(response.status(), path).toBe(legal ? 200 : 404);
    expect(sitemap.includes(`https://portr.dev${path}<`), path).toBe(legal);
  }

  await page.goto("/");
  await expect(page.locator('footer a[href="/privacy"]')).toHaveCount(
    legal ? 1 : 0,
  );
});

test("legal pages fit a phone and offer signup only on the hosted site", async ({
  page,
}) => {
  test.skip(!legal, "built without the legal pages");
  await page.setViewportSize({ width: 360, height: 740 });
  for (const [, path] of LEGAL_PAGES) {
    await page.goto(`${path}.html`);
    await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
    await expect(page.locator('header a[href*="app.portr.dev"]')).toHaveCount(
      hosted ? 2 : 0,
    );
    await expect(page.locator('footer a[href="/pricing"]')).toHaveCount(
      hosted ? 1 : 0,
    );
    await expect(page.locator('footer a[href$="/report-abuse"]')).toHaveCount(
      hosted ? 1 : 0,
    );
    await expect(page.locator('main a[href$="/report-abuse"]')).toHaveCount(
      hosted && path === "/acceptable-use" ? 1 : 0,
    );
    expect(
      await page.evaluate(
        () => document.documentElement.scrollWidth - innerWidth,
      ),
      path,
    ).toBeLessThanOrEqual(0);
  }
});

test.describe("hosted site", () => {
  test.skip(!hosted, "built without PORTR_HOSTED_SITE");

  test("landing page demo follows the port and the name", async ({ page }) => {
    await page.goto("/");
    const name = page.getByRole("textbox", { name: "Subdomain" });
    const address = page.getByTestId("public-address");

    await page.getByLabel("Local port").fill("80x8");
    await name.fill("My API!");
    await expect(page.getByText("Forwarding to localhost:808")).toBeVisible();
    await expect(address).toHaveText("https://my-api.portr.space");

    await name.fill("--");
    await expect(address).toHaveText("https://your-name.portr.space");
  });

  test("copies the command as shown", async ({ page, context }) => {
    await context.grantPermissions(["clipboard-read", "clipboard-write"]);
    await page.goto("/");
    await page.getByLabel("Local port").fill("5173");
    await page.getByRole("button", { name: "Copy command" }).click();
    await expect(page.getByRole("button", { name: "Copied" })).toBeVisible();
    expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(
      "portr http 5173 -s checkout-api",
    );
  });

  test("pricing shows every plan by month and by year", async ({ page }) => {
    await page.goto("/pricing.html");
    for (const id of ["solo", "team"] as const) {
      const card = page.getByRole("region", { name: PLANS[id].name });
      await expect(card).toContainText(`${rupees(PLANS[id].month)}a month`);
      for (const feature of planFeatures(id)) {
        await expect(card.getByText(feature, { exact: true })).toBeVisible();
      }
      await expect(
        card.getByRole("link", { name: `Get ${PLANS[id].name}` }),
      ).toHaveAttribute("href", signup);
    }

    await page.getByRole("button", { name: "Yearly" }).click();
    const team = page.getByRole("region", { name: "Team" });
    await expect(team).toContainText("₹4,999a year");
    await expect(team).toContainText("Saves ₹989 a year");
  });

  for (const path of ["/", "/pricing.html"]) {
    for (const colorScheme of ["light", "dark"] as const) {
      test(`${path} fits a phone in ${colorScheme}`, async ({ page }) => {
        const errors: string[] = [];
        page.on("pageerror", (error) => errors.push(error.message));
        await page.setViewportSize({ width: 360, height: 740 });
        await page.emulateMedia({ colorScheme });
        await page.goto(path);
        await expect(
          page.getByRole("banner").getByRole("link", { name: "Sign up" }),
        ).toHaveAttribute("href", signup);
        await expect(page.locator(".portr-site")).toHaveCSS(
          "background-color",
          colorScheme === "dark" ? "rgb(0, 0, 0)" : "rgb(255, 255, 255)",
        );
        expect(
          await page.evaluate(
            () => document.documentElement.scrollWidth - innerWidth,
          ),
        ).toBeLessThanOrEqual(0);
        expect(errors).toEqual([]);
      });
    }
  }
});
