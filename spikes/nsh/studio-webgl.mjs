// S9 baseline: the frozen web/ WebGL2 develop shaders (GLSL, unchanged) on a
// 640×480 canvas, the exposure uniform changed every frame for 1 s. Same
// browser and rasterizer as studio.mjs, without nsh.
import { readFile } from "node:fs/promises";
import { chromium } from "playwright";
import { serve } from "./static.mjs";

const source = await readFile("../../web/src/features/studio/modules/rendering/developShaders.ts", "utf8");
const grab = (name) => { const at = source.indexOf(`export const ${name} = \``) + `export const ${name} = \``.length; return source.slice(at, source.indexOf("`;", at)); };
const vertex = grab("WEBGL_VERTEX_SHADER");
const fragment = grab("WEBGL_FRAGMENT_SHADER");
const server = await serve("../studio/.nsh/out/Studio");
await new Promise((ready) => server.listen(0, "127.0.0.1", ready));
// CHROME_ARGS picks the GL backend (S9 on the N100 iGPU: "--use-angle=gl-egl --ignore-gpu-blocklist --enable-gpu").
const browser = await chromium.launch({ args: (process.env.CHROME_ARGS ?? "").split(" ").filter(Boolean) });
try {
  const page = await browser.newPage({ viewport: { width: 1000, height: 640 } });
  await page.goto("http://127.0.0.1:" + server.address().port + "/img/photo.png");
  const result = await page.evaluate(async ({ vertex, fragment }) => {
    const img = document.querySelector("img") ?? Object.assign(new Image(), { src: location.href });
    await img.decode();
    const canvas = Object.assign(document.createElement("canvas"), { width: 640, height: 480 });
    document.body.append(canvas);
    const gl = canvas.getContext("webgl2");
    const compile = (type, src) => { const s = gl.createShader(type); gl.shaderSource(s, src); gl.compileShader(s); if (!gl.getShaderParameter(s, gl.COMPILE_STATUS)) throw new Error(gl.getShaderInfoLog(s)); return s; };
    const program = gl.createProgram();
    gl.attachShader(program, compile(gl.VERTEX_SHADER, vertex));
    gl.attachShader(program, compile(gl.FRAGMENT_SHADER, fragment));
    gl.linkProgram(program);
    if (!gl.getProgramParameter(program, gl.LINK_STATUS)) throw new Error(gl.getProgramInfoLog(program));
    gl.useProgram(program);
    const buffer = gl.createBuffer();
    gl.bindBuffer(gl.ARRAY_BUFFER, buffer);
    gl.bufferData(gl.ARRAY_BUFFER, new Float32Array([-1, -1, 0, 1, 1, -1, 1, 1, -1, 1, 0, 0, 1, 1, 1, 0]), gl.STATIC_DRAW);
    for (const [name, offset] of [["a_position", 0], ["a_uv", 8]]) {
      const loc = gl.getAttribLocation(program, name);
      if (loc < 0) continue;
      gl.enableVertexAttribArray(loc);
      gl.vertexAttribPointer(loc, 2, gl.FLOAT, false, 16, offset);
    }
    const texture = gl.createTexture();
    gl.bindTexture(gl.TEXTURE_2D, texture);
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.LINEAR);
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_S, gl.CLAMP_TO_EDGE);
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_T, gl.CLAMP_TO_EDGE);
    gl.texImage2D(gl.TEXTURE_2D, 0, gl.RGBA, gl.RGBA, gl.UNSIGNED_BYTE, img);
    const u = (n) => gl.getUniformLocation(program, n);
    gl.uniform2f(u("u_textureSize"), 640, 480);
    const frames = [];
    await new Promise((done) => {
      let last, start;
      const tick = (now) => {
        if (last) frames.push(now - last);
        last = now;
        start ??= now;
        gl.uniform1f(u("u_exposure"), ((now - start) / 1000) * 1.6);
        gl.drawArrays(gl.TRIANGLE_STRIP, 0, 4);
        if (now - start < 1000) requestAnimationFrame(tick); else done();
      };
      requestAnimationFrame(tick);
    });
    frames.sort((a, b) => a - b);
    return { frames: frames.length, p50: frames[frames.length >> 1], p95: frames[Math.ceil(frames.length * 0.95) - 1], max: frames.at(-1) };
  }, { vertex, fragment });
  console.log("web/ WebGL2 develop, 640x480:", JSON.stringify(result));
} finally {
  await browser.close();
  server.close();
}
