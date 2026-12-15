import { chromium, expect } from "@playwright/test";

const [url, kind, steer] = process.argv.slice(2);
const sameTurn = steer === "true" || (steer === undefined && kind === "task");
const browser = await chromium.launch();
try {
  const width = kind === "task" ? 1180 : 390;
  const page = await browser.newPage({ viewport: { width, height: 820 } });
  const { origin } = new URL(url);
  const session = await page.request.post(`${origin}/api/operator-session`, { headers: { Origin: origin } });
  expect(session.status()).toBe(204);
  const errors = [];
  page.on("pageerror", (error) => errors.push(error.message));
  page.on("response", (response) => {
    if (response.status() >= 400) errors.push(`${response.status()} ${new URL(response.url()).pathname}`);
  });
  await page.goto(url);
  const composer = page.getByRole("textbox", { name: /^(Task|Session) message$/ });
  const button = (name) => page.getByRole("button", { name, exact: true });
  const queue = page.getByRole("region", { name: "Message delivery" });
  for (const message of ["first", "second", "third"]) {
    await composer.fill(message);
    await button("Queue for next turn").click();
    await expect(queue.getByText(message, { exact: true })).toBeVisible();
  }
  await page.reload();
  await expect(queue.getByText("Queued", { exact: true })).toHaveCount(3);
  await expect(button(`Stop ${kind}`)).toBeEnabled();
  await composer.fill("preserve this draft");
  await button(sameTurn ? "Steer with second" : "Interrupt and send second").click();
  await expect(queue.getByText("Queued", { exact: true })).toHaveCount(2);
  await expect(queue.locator("summary")).toHaveText(sameTurn ? "Steer accepted" : "Turn started");
  await button("Cancel queued message first").click();
  await expect(queue.getByText("Queued", { exact: true })).toHaveCount(1);
  await expect(composer).toHaveValue("preserve this draft");
  await expect(queue.getByText("third", { exact: true })).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);
  await button(`Stop ${kind}`).click();
  await button("Stop").click();
  await expect(queue.getByText("Queued", { exact: true })).toHaveCount(0, { timeout: 20000 });
  await expect(button(`Stop ${kind}`)).toHaveCount(0);
  expect(errors).toEqual([]);
} finally {
  await browser.close();
}
