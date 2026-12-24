// The Studio export worker (built into host.js by scripts/build-host.mjs, after
// studio-wasm's wasm-bindgen glue): the original is decoded, turned and flipped
// on a canvas, developed by develop_rgba (crates/studio-core, the same maths as
// the preview's shader), and encoded. Never on the page thread.
// `__STUDIO_WASM__` is the base64 module. A desktop app exports with
// crates/studio-export instead: a change to what is drawn here goes there too.
initSync({ module: Uint8Array.from(atob(__STUDIO_WASM__), (c) => c.charCodeAt(0)) });

// web/'s drawTextLayer (renderLayers.ts), first slice: every size and offset is
// a fraction of the composed output, so a layer draws the same at any export
// size. Solid fill, outline, shadow, the background block, tracking,
// alignment, line height, rotation and opacity. (web/ composites stroke and
// fill on a scratch canvas so the shadow falls from the merged glyph; here the
// shadow falls from each pass.)
const withOpacity = (hex, opacity) => {
  if (/^rgba?\(/i.test(hex || "") && (opacity === undefined || opacity >= 1)) return hex;
  const value = /^#([0-9a-f]{6})$/i.exec(hex || "")?.[1] ?? "ffffff";
  const n = parseInt(value, 16);
  return `rgba(${n >> 16}, ${(n >> 8) & 255}, ${n & 255}, ${Math.min(1, Math.max(0, opacity ?? 1))})`;
};
const caseOf = (layer) => {
  const value = layer.text ?? "";
  if (layer.textCase === "upper") return value.toUpperCase();
  if (layer.textCase === "lower") return value.toLowerCase();
  if (layer.textCase === "title") return value.replace(/\S+/g, (word) => word.charAt(0).toUpperCase() + word.slice(1));
  return value;
};
function drawText(ctx, layer, width, height) {
  const text = caseOf(layer);
  if (!text) return;
  const font = layer.font ?? {};
  const fontPx = (font.size ?? 0.06) * width;
  ctx.save();
  ctx.translate(layer.x * width, layer.y * height);
  if (layer.rotation) ctx.rotate((layer.rotation * Math.PI) / 180);
  ctx.globalAlpha = Math.min(1, Math.max(0, layer.opacity ?? 1));
  ctx.font = `${font.italic ? "italic " : ""}${font.weight ?? 400} ${fontPx}px "${font.family ?? "sans-serif"}", sans-serif`;
  ctx.letterSpacing = `${(font.tracking ?? 0) * fontPx}px`;
  ctx.textAlign = "left";
  ctx.textBaseline = "middle";
  const lines = text.split("\n");
  const widths = lines.map((line) => (line ? ctx.measureText(line).width : 0));
  const block = Math.max(0, ...widths);
  const lineHeight = fontPx * (font.lineHeight ?? 1.2);
  const lineX = (i) => (layer.align === "left" ? -block / 2 : layer.align === "right" ? block / 2 - widths[i] : -widths[i] / 2);
  const lineY = (i) => (i - (lines.length - 1) / 2) * lineHeight;
  // The background block (from frame presets), padded in fractions of the font.
  if (layer.background?.fill?.kind === "solid") {
    const pad = layer.background.padding ?? {};
    const height = lineHeight * lines.length;
    const x = -block / 2 - (pad.left ?? 0) * fontPx;
    const y = -height / 2 - (pad.top ?? 0) * fontPx;
    ctx.fillStyle = withOpacity(layer.background.fill.color, layer.background.fill.opacity);
    ctx.fillRect(x, y, block + ((pad.left ?? 0) + (pad.right ?? 0)) * fontPx, height + ((pad.top ?? 0) + (pad.bottom ?? 0)) * fontPx);
  }
  if (layer.shadow) {
    ctx.shadowColor = withOpacity(layer.shadow.color, layer.shadow.opacity);
    ctx.shadowBlur = layer.shadow.blur * width;
    ctx.shadowOffsetX = layer.shadow.offsetX * width;
    ctx.shadowOffsetY = layer.shadow.offsetY * width;
  }
  // The outline under the fill, twice as wide (a stroke straddles the path).
  if (layer.stroke && layer.stroke.width > 0) {
    ctx.strokeStyle = layer.stroke.color;
    ctx.lineWidth = layer.stroke.width * width * 2;
    ctx.lineJoin = "round";
    lines.forEach((line, i) => line && ctx.strokeText(line, lineX(i), lineY(i)));
  }
  ctx.fillStyle = layer.fill?.kind === "solid" ? withOpacity(layer.fill.color, layer.fill.opacity) : "#ffffff";
  lines.forEach((line, i) => line && ctx.fillText(line, lineX(i), lineY(i)));
  ctx.restore();
}
function drawLogo(ctx, layer, width, height, logoBitmaps) {
  const key = `${layer.brand}:${layer.variant}:${layer.color ?? "original"}`;
  const image = logoBitmaps?.[key];
  if (!image) return;
  const widthPx = (layer.size ?? 0.08) * width;
  const heightPx = image.height > 0 ? (widthPx * image.height) / image.width : widthPx;
  ctx.save();
  ctx.imageSmoothingEnabled = true;
  ctx.imageSmoothingQuality = "high";
  ctx.translate(layer.x * width, layer.y * height);
  if (layer.rotation) ctx.rotate((layer.rotation * Math.PI) / 180);
  ctx.globalAlpha = Math.min(1, Math.max(0, layer.opacity ?? 1));
  if (layer.shadow) {
    ctx.shadowColor = withOpacity(layer.shadow.color, layer.shadow.opacity);
    ctx.shadowBlur = layer.shadow.blur * width;
    ctx.shadowOffsetX = layer.shadow.offsetX * width;
    ctx.shadowOffsetY = layer.shadow.offsetY * width;
  }
  ctx.drawImage(image, -widthPx / 2, -heightPx / 2, widthPx, heightPx);
  ctx.restore();
}

// web/'s preserveExif (modules/export/exif.ts), for JPEG, without ExifTool:
// the original's EXIF segment is carried onto the export with web/'s two
// corrections — Orientation 1 (the turn is in the pixels) and the pixel
// dimensions set to the export's — and the embedded thumbnail (IFD1) dropped,
// since it would still show the unedited photo. WebP carries it too (an EXIF
// chunk); PNG goes without.
function exifSegment(bytes) {
  if (bytes[0] !== 0xff || bytes[1] !== 0xd8) return null;
  let at = 2;
  while (at + 4 < bytes.length && bytes[at] === 0xff) {
    const marker = bytes[at + 1];
    const length = (bytes[at + 2] << 8) | bytes[at + 3];
    if (marker === 0xda) break;
    if (marker === 0xe1 && String.fromCharCode(...bytes.subarray(at + 4, at + 10)) === "Exif\0\0") return bytes.slice(at, at + 2 + length);
    at += 2 + length;
  }
  return null;
}
function correctExif(segment, width, height) {
  const tiff = 10;
  const view = new DataView(segment.buffer, segment.byteOffset, segment.byteLength);
  const little = view.getUint16(tiff) === 0x4949;
  const u16 = (o) => view.getUint16(tiff + o, little);
  const u32 = (o) => view.getUint32(tiff + o, little);
  const setValue = (entry, value) => {
    const type = u16(entry + 2);
    if (type === 3) view.setUint16(tiff + entry + 8, value, little);
    else if (type === 4) view.setUint32(tiff + entry + 8, value, little);
  };
  const ifd0 = u32(4);
  const count = u16(ifd0);
  let exifIfd = 0;
  for (let i = 0; i < count; i++) {
    const entry = ifd0 + 2 + i * 12;
    const tag = u16(entry);
    if (tag === 0x0112) setValue(entry, 1);
    if (tag === 0x8769) exifIfd = u32(entry + 8);
  }
  view.setUint32(tiff + ifd0 + 2 + count * 12, 0, little);
  if (exifIfd) {
    const n = u16(exifIfd);
    for (let i = 0; i < n; i++) {
      const entry = exifIfd + 2 + i * 12;
      const tag = u16(entry);
      if (tag === 0xa002) setValue(entry, width);
      if (tag === 0xa003) setValue(entry, height);
    }
  }
  return segment;
}
// WebP carries EXIF in an `EXIF` chunk (the TIFF data, no "Exif\0\0"), which
// needs the extended header: a VP8X chunk with the EXIF flag and the canvas
// size. A simple (VP8/VP8L) file gains one; an extended one gains the flag.
function webpWithExif(bytes, tiff, width, height) {
  const text = (at) => String.fromCharCode(...bytes.subarray(at, at + 4));
  if (text(0) !== "RIFF" || text(8) !== "WEBP") return null;
  const le32 = (value) => new Uint8Array([value & 255, (value >> 8) & 255, (value >> 16) & 255, (value >>> 24) & 255]);
  const le24 = (value) => new Uint8Array([value & 255, (value >> 8) & 255, (value >> 16) & 255]);
  let body = bytes.subarray(12);
  if (text(12) === "VP8X") {
    body = body.slice();
    body[8] |= 0x08;
  } else {
    const vp8x = new Uint8Array(18);
    vp8x.set([86, 80, 56, 88], 0);
    vp8x.set(le32(10), 4);
    vp8x[8] = 0x08;
    vp8x.set(le24(width - 1), 12);
    vp8x.set(le24(height - 1), 15);
    const joined = new Uint8Array(vp8x.length + body.length);
    joined.set(vp8x, 0);
    joined.set(body, vp8x.length);
    body = joined;
  }
  const pad = tiff.length % 2;
  const chunk = new Uint8Array(8 + tiff.length + pad);
  chunk.set([69, 88, 73, 70], 0);
  chunk.set(le32(tiff.length), 4);
  chunk.set(tiff, 8);
  const size = 4 + body.length + chunk.length;
  return new Blob([new Uint8Array([82, 73, 70, 70]), le32(size), new Uint8Array([87, 69, 66, 80]), body, chunk], { type: "image/webp" });
}
async function withExif(blob, original, width, height) {
  const segment = exifSegment(original);
  if (!segment || (blob.type !== "image/jpeg" && blob.type !== "image/webp")) return blob;
  try {
    const bytes = new Uint8Array(await blob.arrayBuffer());
    const corrected = correctExif(segment, width, height);
    if (blob.type === "image/webp") return webpWithExif(bytes, corrected.subarray(10), width, height) ?? blob;
    return new Blob([bytes.subarray(0, 2), corrected, bytes.subarray(2)], { type: "image/jpeg" });
  } catch {
    return blob;
  }
}

// web/'s canvas (canvasSpec.ts resolveCanvasGeometry), first slice: padding
// around the photo, each side a fraction of the photo's short edge, filled
// solid, with a gradient, or frosted (the photo itself, overscanned and
// blurred); the photo's corner radius, the scrim over the photo, the vignette,
// and the outer corners (cleared to transparent).
function drawScrim(ctx, scrim, x, y, width, height) {
  const bandHeight = Math.min(1, Math.max(0, scrim?.height ?? 0)) * height;
  if (bandHeight <= 0) return;
  const fromTop = scrim.edge === "top";
  const bandY = fromTop ? y : y + height - bandHeight;
  const gradient = ctx.createLinearGradient(0, fromTop ? bandY + bandHeight : bandY, 0, fromTop ? bandY : bandY + bandHeight);
  gradient.addColorStop(0, scrim.from);
  gradient.addColorStop(1, scrim.to);
  ctx.save();
  ctx.fillStyle = gradient;
  ctx.fillRect(x, bandY, width, bandHeight);
  ctx.restore();
}
function compose(photo, spec) {
  if (!spec) return photo;
  const pad = spec.pad ?? { top: 0, right: 0, bottom: 0, left: 0 };
  const active = pad.top > 0 || pad.right > 0 || pad.bottom > 0 || pad.left > 0 || spec.outerRadius > 0 || spec.innerRadius > 0 || spec.vignette > 0 || Boolean(spec.scrim);
  if (!active) return photo;
  const short = Math.min(photo.width, photo.height);
  const px = { top: Math.round(pad.top * short), right: Math.round(pad.right * short), bottom: Math.round(pad.bottom * short), left: Math.round(pad.left * short) };
  const out = new OffscreenCanvas(photo.width + px.left + px.right, photo.height + px.top + px.bottom);
  const ctx = out.getContext("2d");
  // background -> photo (inner radius) -> vignette -> outer radius (web/'s order).
  const bg = spec.background ?? { kind: "solid", color: "#ffffff" };
  if (bg.kind === "gradient") {
    const angle = ((bg.angle ?? 0) * Math.PI) / 180;
    const cx = out.width / 2,
      cy = out.height / 2,
      r = Math.hypot(out.width, out.height) / 2;
    const gradient = ctx.createLinearGradient(cx - Math.cos(angle) * r, cy - Math.sin(angle) * r, cx + Math.cos(angle) * r, cy + Math.sin(angle) * r);
    gradient.addColorStop(0, bg.from);
    gradient.addColorStop(1, bg.to);
    ctx.fillStyle = gradient;
    ctx.fillRect(0, 0, out.width, out.height);
  } else if (bg.kind === "frosted") {
    // The photo covers the output past its bounds, so the blur has a photo to
    // read at the edges; then it is dimmed (below 0) or lightened.
    const cover = Math.max(out.width / photo.width, out.height / photo.height) * bg.overscan;
    const width = photo.width * cover,
      height = photo.height * cover;
    ctx.filter = `blur(${bg.blur * Math.min(out.width, out.height)}px)`;
    ctx.drawImage(photo, (out.width - width) / 2, (out.height - height) / 2, width, height);
    ctx.filter = "none";
    const level = Math.round((bg.brightness > 0 ? bg.brightness : 1 + bg.brightness) * 255);
    ctx.save();
    ctx.globalCompositeOperation = bg.brightness > 0 ? "lighter" : "multiply";
    ctx.fillStyle = `rgb(${level},${level},${level})`;
    ctx.fillRect(0, 0, out.width, out.height);
    ctx.restore();
  } else {
    ctx.fillStyle = bg.color ?? "#ffffff";
    ctx.fillRect(0, 0, out.width, out.height);
  }
  const inner = (spec.innerRadius ?? 0) * short;
  ctx.save();
  if (inner > 0) {
    ctx.beginPath();
    ctx.roundRect(px.left, px.top, photo.width, photo.height, inner);
    ctx.clip();
  }
  ctx.drawImage(photo, px.left, px.top);
  if (spec.scrim) drawScrim(ctx, spec.scrim, px.left, px.top, photo.width, photo.height);
  ctx.restore();
  const amount = Math.min(1, Math.max(0, spec.vignette ?? 0));
  if (amount > 0) {
    const cx = out.width / 2,
      cy = out.height / 2;
    const gradient = ctx.createRadialGradient(cx, cy, 0, cx, cy, Math.hypot(cx, cy));
    for (let i = 0; i <= 16; i++) {
      const t = i / 16;
      const c = Math.round(Math.min(1, Math.max(0, 1 - t * t * amount)) * 255);
      gradient.addColorStop(t, `rgb(${c},${c},${c})`);
    }
    ctx.save();
    ctx.globalCompositeOperation = "multiply";
    ctx.fillStyle = gradient;
    ctx.fillRect(0, 0, out.width, out.height);
    ctx.restore();
  }
  const outer = (spec.outerRadius ?? 0) * Math.min(out.width, out.height);
  if (outer > 0) {
    ctx.save();
    ctx.globalCompositeOperation = "destination-in";
    ctx.beginPath();
    ctx.roundRect(0, 0, out.width, out.height, outer);
    ctx.fillStyle = "#000";
    ctx.fill();
    ctx.restore();
  }
  return out;
}

// web/'s loadStudioFonts in the worker: the faces the text layers name, added
// to the worker's own font set before anything is measured, so measuring and
// drawing use the same face. A face that fails leaves that text in a fallback.
const loadedFaces = new Set();
async function loadFaces(fonts, layers) {
  if (typeof FontFace === "undefined" || !self.fonts) return;
  const families = new Set(layers.filter((layer) => layer?.type === "text").map((layer) => layer.font?.family));
  await Promise.allSettled(
    fonts
      .filter((face) => families.has(face.family) && !loadedFaces.has(face.url))
      .map(async (face) => {
        const loaded = await new FontFace(face.family, `url(${face.url})`, { weight: String(face.weight), style: face.style }).load();
        self.fonts.add(loaded);
        loadedFaces.add(face.url);
      }),
  );
}

// Sample every fourth pixel after the scrim,
// before drawing any glyphs. Regions are relative to the turned output.
function luminance(ctx, { x, y, width, height }) {
  const w = ctx.canvas.width,
    h = ctx.canvas.height;
  const left = Math.max(0, Math.round(x * w)),
    top = Math.max(0, Math.round(y * h));
  const right = Math.min(w, Math.round((x + width) * w)),
    bottom = Math.min(h, Math.round((y + height) * h));
  if (right <= left || bottom <= top) return 0.3;
  const { data } = ctx.getImageData(left, top, right - left, bottom - top);
  let sum = 0;
  for (let i = 0; i < data.length; i += 16) sum += 0.299 * data[i] + 0.587 * data[i + 1] + 0.114 * data[i + 2];
  return sum / Math.ceil(data.length / 16) / 255;
}

async function develop({
  url,
  regions,
  headers = {},
  adjustments,
  crop = null,
  rotation = 0,
  flipHorizontal = false,
  flipVertical = false,
  type = "image/jpeg",
  quality = 0.92,
  maxEdge = 0,
  layers = [],
  canvas: spec = null,
  fonts = [],
  logoBitmaps = {},
}) {
  await loadFaces(fonts, layers);
  const response = await fetch(url, { headers, credentials: "include" });
  if (!response.ok) throw new Error(`source: ${response.status}`);
  const source = await response.blob();
  const original = regions ? null : new Uint8Array(await source.arrayBuffer());
  const bitmap = await createImageBitmap(source);
  // The crop (source pixels, clamped), then the long edge (web/'s applyGeometry).
  if (regions && crop) {
    crop = { x: crop.x * bitmap.width, y: crop.y * bitmap.height, width: crop.width * bitmap.width, height: crop.height * bitmap.height };
  }
  const sx = crop ? Math.max(0, Math.round(crop.x)) : 0;
  const sy = crop ? Math.max(0, Math.round(crop.y)) : 0;
  const sw = crop ? Math.min(bitmap.width - sx, Math.max(1, Math.round(crop.width))) : bitmap.width;
  const sh = crop ? Math.min(bitmap.height - sy, Math.max(1, Math.round(crop.height))) : bitmap.height;
  const scale = maxEdge > 0 ? Math.min(1, maxEdge / Math.max(sw, sh)) : 1;
  const w = Math.max(1, Math.round(sw * scale));
  const h = Math.max(1, Math.round(sh * scale));
  const quarter = ((rotation % 360) + 360) % 180 === 90;
  const canvas = new OffscreenCanvas(quarter ? h : w, quarter ? w : h);
  const context = canvas.getContext("2d");
  context.translate(canvas.width / 2, canvas.height / 2);
  context.rotate((rotation * Math.PI) / 180);
  context.scale(flipHorizontal ? -1 : 1, flipVertical ? -1 : 1);
  context.drawImage(bitmap, sx, sy, sw, sh, -w / 2, -h / 2, w, h);
  bitmap.close();
  const image = context.getImageData(0, 0, canvas.width, canvas.height);
  image.data.set(develop_rgba(new Uint8Array(image.data.buffer), canvas.width, adjustments));
  context.setTransform(1, 0, 0, 1, 0, 0);
  context.putImageData(image, 0, 0);
  const out = compose(canvas, spec);
  const outContext = out.getContext("2d");
  if (regions) return regions.map((region) => luminance(outContext, region));
  try {
    for (const layer of layers) {
      if (layer?.type === "text") drawText(outContext, layer, out.width, out.height);
      else if (layer?.type === "logo") drawLogo(outContext, layer, out.width, out.height, logoBitmaps);
    }
  } finally {
    for (const bitmap of Object.values(logoBitmaps)) bitmap?.close?.();
  }
  return withExif(await out.convertToBlob({ type, quality }), original, out.width, out.height);
}

self.onmessage = async ({ data }) => {
  try {
    const result = await develop(data);
    self.postMessage({ requestId: data.requestId, result });
  } catch (error) {
    self.postMessage({ requestId: data.requestId, error: String(error?.message ?? error) });
  }
};
