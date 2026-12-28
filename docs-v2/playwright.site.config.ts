import { defineConfig } from "@playwright/test";

const executablePath = process.env.PLAYWRIGHT_CHROMIUM_PATH;

// Checks the built site in ./out. Build first, with the same PORTR_HOSTED_SITE
// value as the test run.
export default defineConfig({
  testDir: "./tests/site",
  fullyParallel: true,
  forbidOnly: Boolean(process.env.CI),
  reporter: "list",
  use: {
    baseURL: "http://127.0.0.1:3016",
    locale: "en-US",
    launchOptions: executablePath ? { executablePath } : {},
  },
  webServer: {
    command: "python3 -m http.server 3016 --bind 127.0.0.1 --directory out",
    url: "http://127.0.0.1:3016",
    reuseExistingServer: false,
  },
});
