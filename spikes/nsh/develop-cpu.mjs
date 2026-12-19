// CPU port of the frozen develop shader (web/.../developShaders.ts, WGSL),
// line for line, as the golden reference for the ShaderEffect preview.
const LUMA = [0.2126, 0.7152, 0.0722];
const luma = (c) => c[0] * LUMA[0] + c[1] * LUMA[1] + c[2] * LUMA[2];
const mix = (a, b, t) => a + (b - a) * t;
const mix3 = (a, b, t) => a.map((v, i) => mix(v, b[i], Array.isArray(t) ? t[i] : t));
const smoothstep = (e0, e1, x) => { const t = Math.min(1, Math.max(0, (x - e0) / (e1 - e0))); return t * t * (3 - 2 * t); };
const s2l = (v) => (v <= 0.04045 ? v / 12.92 : Math.pow((v + 0.055) / 1.055, 2.4));
const l2s = (v) => { const c = Math.min(1, Math.max(0, v)); return c <= 0.0031308 ? c * 12.92 : 1.055 * Math.pow(c, 1 / 2.4) - 0.055; };

function shadowMult(l, sh, bl) {
  let mult = 1;
  const s = Math.max(l, 0.0001);
  if (bl !== 0 && s < 0.05) { const x = s / 0.05; mult *= mix(1, Math.min(Math.pow(2, bl * 0.75), 3.9), (1 - x) * (1 - x)); }
  if (sh !== 0 && s < 0.1) { const x = s / 0.1; mult *= mix(1, Math.min(Math.pow(2, sh * 1.5), 3.9), (1 - x) * (1 - x)); }
  return mult;
}
function tonal(color, blurredIn, con, sh, wh, bl) {
  let rgb = color.slice();
  let blurred = blurredIn.slice();
  if (wh !== 0) { const m = 1 / Math.max(1 - wh * 0.25, 0.01); rgb = rgb.map((v) => v * m); blurred = blurred.map((v) => v * m); }
  const pl = luma(rgb.map((v) => Math.max(v, 0)));
  const blu = luma(blurred.map((v) => Math.max(v, 0)));
  const halo = smoothstep(0.05, 0.25, Math.abs(Math.sqrt(Math.max(pl, 0.0001)) - Math.sqrt(Math.max(blu, 0.0001))));
  if (sh !== 0 || bl !== 0) { const m = mix(shadowMult(Math.max(blu, 0.0001), sh, bl), shadowMult(Math.max(pl, 0.0001), sh, bl), halo); rgb = rgb.map((v) => v * m); }
  if (con !== 0) {
    const safe = rgb.map((v) => Math.max(v, 0));
    const strength = Math.pow(2, con * 1.25);
    rgb = safe.map((v, i) => {
      const p = Math.min(1, Math.max(0, Math.pow(v, 1 / 2.2)));
      const curved = p < 0.5 ? 0.5 * Math.pow(2 * p, strength) : 1 - 0.5 * Math.pow(2 * (1 - p), strength);
      return mix(Math.pow(curved, 2.2), rgb[i], smoothstep(1, 1.01, v));
    });
  }
  return rgb;
}
function highlights(c, adj) {
  if (adj === 0) return c;
  const pl = luma(c.map((v) => Math.max(v, 0)));
  const mask = smoothstep(0.3, 0.95, Math.tanh(Math.max(pl, 0.0001) * 1.5));
  if (mask < 0.001) return c;
  let out;
  if (adj < 0) {
    const nl = pl <= 1 ? Math.pow(pl, 1 - adj * 1.75) : 1 + (pl - 1) / (1 + (pl - 1) * -adj * 6);
    const toned = c.map((v) => v * (nl / Math.max(pl, 0.0001)));
    out = mix3(toned, [nl, nl, nl], smoothstep(1, 10, pl));
  } else out = c.map((v) => v * Math.pow(2, adj * 1.75));
  return mix3(c, out, mask);
}
function creative(c, sat, vib) {
  let p = c.slice();
  const l = luma(p);
  if (sat !== 0) p = mix3([l, l, l], p, 1 + sat);
  if (vib === 0) return p;
  const max = Math.max(...p), min = Math.min(...p), d = max - min;
  if (d < 0.02) return p;
  const cs = d / Math.max(max, 0.001);
  const amount = vib > 0 ? vib * (1 - smoothstep(0.4, 0.9, cs)) * 3 : vib * (1 - smoothstep(0.2, 0.8, cs));
  return mix3([l, l, l], p, 1 + amount);
}
const balance = (c, t, n) => [c[0] * (1 + t * 0.2) * (1 + n * 0.25), c[1] * (1 + t * 0.05) * (1 - n * 0.25), c[2] * (1 - t * 0.2) * (1 + n * 0.25)];

/** Develops an RGB(A) image ({ w, h, channels, pixels }) with the 13 parameters. */
export function develop(img, a) {
  const { w, h, channels, pixels } = img;
  const lin = new Float32Array(w * h * 3);
  for (let i = 0; i < w * h; i++) for (let k = 0; k < 3; k++) lin[i * 3 + k] = s2l(pixels[i * channels + k] / 255);
  const at = (x, y) => { const i = (Math.min(h - 1, Math.max(0, y)) * w + Math.min(w - 1, Math.max(0, x))) * 3; return [lin[i], lin[i + 1], lin[i + 2]]; };
  const out = new Uint8Array(w * h * 3);
  for (let y = 0; y < h; y++) {
    for (let x = 0; x < w; x++) {
      let color = at(x, y);
      const blurred = [0, 0, 0];
      for (let dy = -1; dy <= 1; dy++) for (let dx = -1; dx <= 1; dx++) { const s = at(x + dx, y + dy); blurred[0] += s[0] / 9; blurred[1] += s[1] / 9; blurred[2] += s[2] / 9; }
      color = mix3(color, blurred, Math.min(1, Math.max(0, a.noise_reduction / 100)) * 0.75);
      const sharp = Math.max(a.sharpness / 100, 0) * 0.65;
      color = color.map((v, i) => Math.max(v + (v - blurred[i]) * sharp, 0));
      color = color.map((v) => v * Math.pow(2, a.exposure));
      color = highlights(color, a.highlights / 100);
      color = tonal(color, blurred, a.contrast / 100, a.shadows / 100, a.whites / 100, a.blacks / 100);
      color = balance(color, a.temperature / 100, a.tint / 100);
      color = creative(color, a.saturation / 100, a.vibrance / 100);
      const clarity = a.clarity / 100;
      if (clarity !== 0) { const l = luma(color); color = mix3([l, l, l], color, 1 + clarity * 0.18); }
      for (let k = 0; k < 3; k++) out[(y * w + x) * 3 + k] = Math.round(l2s(color[k]) * 255);
    }
  }
  return out;
}
