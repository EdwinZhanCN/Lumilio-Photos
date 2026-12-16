// S2 follow-up: does a touch flick page the List, with and without zoomable
// Scroll pages? Uses the packaged viewer and its images from viewer.mjs.
import { chromium } from "playwright";
import { serve } from "./static.mjs";

const server = await serve("../viewer/.nsh/out/Viewer");
await new Promise((ready) => server.listen(0, "127.0.0.1", ready));
const origin = "http://127.0.0.1:" + server.address().port;
const browser = await chromium.launch();
try {
  for (const mode of ["", "?plain=1"]) {
    for (const [label, gesture] of [
      ["single wheel 400", null],
      ["raw touch events", "raw"],
      ["raw touch, mobile context", "mobile"],
    ]) {
      const context = await browser.newContext({ viewport: { width: 1280, height: 760 }, hasTouch: true, isMobile: gesture === "mobile" });
      const page = await context.newPage();
      await page.goto(origin + "/" + mode);
      await page.getByText(/^Viewer index=0/).filter({ visible: true }).first().waitFor();
      await page.waitForTimeout(800);
      const cdp = await context.newCDPSession(page);
      if (gesture === "raw" || gesture === "mobile") {
        const at = (x) => [{ x, y: 400, id: 1 }];
        await cdp.send("Input.dispatchTouchEvent", { type: "touchStart", touchPoints: at(1000) });
        for (let i = 1; i <= 12; i++) {
          await cdp.send("Input.dispatchTouchEvent", { type: "touchMove", touchPoints: at(1000 - i * 60) });
          await page.waitForTimeout(16);
        }
        await cdp.send("Input.dispatchTouchEvent", { type: "touchEnd", touchPoints: [] });
      } else if (gesture) await cdp.send("Input.synthesizeScrollGesture", gesture);
      else { await page.mouse.move(640, 400); await page.mouse.wheel(400, 0); }
      await page.waitForTimeout(1500);
      const text = await page.getByText(/^Viewer /).filter({ visible: true }).first().textContent();
      let pinch = "";
      if (gesture === "raw") {
        // Two fingers apart on the photo: does pinch still zoom?
        const fingers = (d) => [{ x: 640 - d, y: 400, id: 1 }, { x: 640 + d, y: 400, id: 2 }];
        await cdp.send("Input.dispatchTouchEvent", { type: "touchStart", touchPoints: fingers(40) });
        for (let i = 1; i <= 12; i++) {
          await cdp.send("Input.dispatchTouchEvent", { type: "touchMove", touchPoints: fingers(40 + i * 15) });
          await page.waitForTimeout(16);
        }
        await cdp.send("Input.dispatchTouchEvent", { type: "touchEnd", touchPoints: [] });
        await page.waitForTimeout(800);
        const after = await page.getByText(/^Viewer /).filter({ visible: true }).first().textContent();
        pinch = " pinch " + /zoom=[\d.]+/.exec(after)[0];
      }
      console.log(mode || "zoomable", label, "->", /index=\d+/.exec(text)[0] + pinch);
      await context.close();
    }
  }
} finally {
  await browser.close();
  server.close();
}
