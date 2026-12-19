// S9 follow-up: which Chromium flags give headless Chromium on Radxa's N100 a
// hardware WebGL renderer (Mesa iris through ANGLE) rather than SwiftShader.
import { chromium } from "playwright";

const sets = {
  default: [],
  "angle-gl-egl": ["--use-angle=gl-egl", "--ignore-gpu-blocklist", "--enable-gpu"],
  "angle-vulkan": ["--use-angle=vulkan", "--enable-features=Vulkan", "--ignore-gpu-blocklist", "--enable-gpu"],
  "gl-egl": ["--use-gl=egl", "--ignore-gpu-blocklist", "--enable-gpu"],
};
for (const [name, args] of Object.entries(sets)) {
  const browser = await chromium.launch({ args });
  const page = await browser.newPage();
  const renderer = await page.evaluate(() => {
    const gl = document.createElement("canvas").getContext("webgl2");
    if (!gl) return "no webgl2";
    const info = gl.getExtension("WEBGL_debug_renderer_info");
    return info ? gl.getParameter(info.UNMASKED_RENDERER_WEBGL) : gl.getParameter(gl.RENDERER);
  });
  console.log(name.padEnd(14), renderer);
  await browser.close();
}
