// Its hex colours are image content colours (contract 6): template text and logo ink.
// Turns a declarative FrameTemplate + EXIF into a CanvasSpec and normal Layers.
// Pure and DOM-free: runs identically in QuickJS tests and browser hosts.

import { normalizeCanvasBackground, normalizeCanvasScrim, type CanvasSpec } from "./canvasSpec";
import { FRAME_FONT_ROLES } from "./fonts";
import { createLogoLayer, createTextLayer, type Layer, type TextLayer } from "./layers";
import { formatExifLine, resolveTextTokens, type FrameExif } from "./frameExif";
import type { FrameTemplate, TemplateAnchor, TemplateElement, TemplateTextStyle } from "./frameTemplate";
import { matchBrand, pickVariant, resolveLogoColor, type LogoBrand, type LogoRequest } from "./logoRegistry";

export type ExpandContext = {
  photoWidth: number;
  photoHeight: number;
  exif: FrameExif;
  logoColor?: string | null;
  measureTextWidth?: (layer: TextLayer, outWidth: number) => number;
  sampleLuminance?: (x: number, y: number, width: number, height: number) => number;
};

export type ExpandedTemplate = {
  canvas: CanvasSpec;
  layers: Layer[];
  logoRequests: LogoRequest[];
};

type Geometry = {
  wref: number;
  photoHeight: number;
  padPx: { top: number; right: number; bottom: number; left: number };
  outWidth: number;
  outHeight: number;
};

type ResolvedAnchor = {
  x: number;
  y: number;
  align: "left" | "center" | "right";
};

function charAdvance(ch: string): number {
  const code = ch.charCodeAt(0);
  if (code >= 0x3400 && code <= 0x9fff) return 1.0;
  if (ch === " ") return 0.28;
  if ("ilI1.,|:;'![]()".includes(ch)) return 0.34;
  if ("fjrts-/\\".includes(ch)) return 0.42;
  if ("mwMW@#%&".includes(ch)) return 0.84;
  if (code >= 65 && code <= 90) return 0.68;
  return 0.56;
}

/** Pure-TS width estimate used when no canvas measurement callback is supplied. */
export function estimateTextWidth(layer: TextLayer, outWidth: number): number {
  const fontPx = layer.font.size * outWidth;
  const trackingPx = layer.font.tracking * fontPx;
  const lines = layer.text.split("\n");
  let maxWidth = 0;
  for (const line of lines) {
    let width = 0;
    for (const ch of line) width += charAdvance(ch) * fontPx;
    if (line.length > 1) width += (line.length - 1) * trackingPx;
    if (width > maxWidth) maxWidth = width;
  }
  return maxWidth;
}

function geometryFor(template: FrameTemplate, ctx: ExpandContext): Geometry {
  const wref = ctx.photoWidth;
  const pad = template.canvas.pad ?? {};
  const padPx = {
    top: (pad.top ?? 0) * wref,
    right: (pad.right ?? 0) * wref,
    bottom: (pad.bottom ?? 0) * wref,
    left: (pad.left ?? 0) * wref,
  };
  return {
    wref,
    photoHeight: ctx.photoHeight,
    padPx,
    outWidth: ctx.photoWidth + padPx.left + padPx.right,
    outHeight: ctx.photoHeight + padPx.top + padPx.bottom,
  };
}

function resolveAnchor(anchor: TemplateAnchor, geom: Geometry): ResolvedAnchor {
  const { wref, padPx, outWidth, outHeight } = geom;
  const inset = (anchor.inset ?? 0.05) * wref;
  const dx = (anchor.dx ?? 0) * wref;
  const dy = (anchor.dy ?? 0) * wref;

  if (anchor.region === "left" || anchor.region === "right") {
    const isLeft = anchor.region === "left";
    const bandLeft = isLeft ? 0 : outWidth - padPx.right;
    const bandWidth = isLeft ? padPx.left : padPx.right;
    const hFraction = anchor.h === "left" ? 0.3 : anchor.h === "right" ? 0.7 : 0.5;
    const vFraction = typeof anchor.v === "number" ? anchor.v : anchor.v === "top" ? 0.12 : anchor.v === "bottom" ? 0.88 : 0.5;
    return { x: bandLeft + bandWidth * hFraction + dx, y: outHeight * vFraction + dy, align: "center" };
  }

  let bandTop: number;
  let bandHeight: number;
  if (anchor.region === "top") {
    bandTop = 0;
    bandHeight = padPx.top;
  } else if (anchor.region === "bottom") {
    bandTop = outHeight - padPx.bottom;
    bandHeight = padPx.bottom;
  } else {
    bandTop = 0;
    bandHeight = outHeight;
  }

  const vFraction = typeof anchor.v === "number" ? anchor.v : anchor.v === "top" ? 0.32 : anchor.v === "bottom" ? 0.68 : 0.5;
  const y = bandTop + bandHeight * vFraction + dy;

  if (anchor.h === "left") return { x: inset + dx, y, align: "left" };
  if (anchor.h === "right") return { x: outWidth - inset + dx, y, align: "right" };
  return { x: outWidth / 2 + dx, y, align: "center" };
}

function elementText(element: TemplateElement, exif: FrameExif): string {
  if (element.type === "text") return resolveTextTokens(element.content, exif);
  if (element.type === "exif") {
    return formatExifLine(exif, element.fields, { labeled: element.labeled, separator: element.separator });
  }
  return "";
}

function groupOffsets(template: FrameTemplate, exif: FrameExif): Map<number, number> {
  const stacks = new Map<string, number[]>();
  template.elements.forEach((element, index) => {
    if (!element.group || element.type === "logo") return;
    if (!elementText(element, exif)) return;
    const members = stacks.get(element.group);
    if (members) members.push(index);
    else stacks.set(element.group, [index]);
  });

  const offsets = new Map<number, number>();
  for (const members of stacks.values()) {
    const lineHeights = members.map((index) => (template.elements[index] as { style: TemplateTextStyle }).style.size * 1.6);
    const total = lineHeights.reduce((sum, height) => sum + height, 0);
    let cursor = -total / 2;
    members.forEach((index, i) => {
      offsets.set(index, cursor + lineHeights[i]! / 2);
      cursor += lineHeights[i]!;
    });
  }
  return offsets;
}

function buildTextLayer(
  text: string,
  style: TemplateTextStyle,
  anchor: ResolvedAnchor,
  geom: Geometry,
  ctx: ExpandContext,
  isOverlay: boolean,
): TextLayer {
  const fontPx = style.size * geom.wref;

  let color = style.color ?? "#141414";
  let shadow: TextLayer["shadow"] = null;

  if (isOverlay) {
    let dark = true;
    if (ctx.sampleLuminance) {
      const luminance = ctx.sampleLuminance(anchor.x - geom.outWidth * 0.17, anchor.y - fontPx * 0.8, geom.outWidth * 0.34, fontPx * 1.6);
      dark = luminance < 0.55;
    }
    color = dark ? "#ffffff" : "#141414";
    shadow = { color: dark ? "#000000" : "#ffffff", opacity: 0.38, blur: (fontPx * 0.4) / geom.outWidth, offsetX: 0, offsetY: 0 };
  }

  const layer = createTextLayer({
    text,
    font: {
      family: FRAME_FONT_ROLES[style.font],
      weight: style.weight ?? 400,
      italic: style.italic ?? false,
      size: fontPx / geom.outWidth,
      tracking: style.tracking ?? 0,
      lineHeight: 1.2,
    },
    align: "center",
    fill: { kind: "solid", color, opacity: 1 },
    opacity: style.opacity ?? 1,
    rotation: style.rotation ?? 0,
    shadow,
    fromTemplate: true,
    x: anchor.x / geom.outWidth,
    y: anchor.y / geom.outHeight,
  });

  if (anchor.align !== "center" && !layer.rotation) {
    const width = (ctx.measureTextWidth ?? estimateTextWidth)(layer, geom.outWidth);
    const direction = anchor.align === "left" ? 1 : -1;
    layer.x = (anchor.x + (direction * width) / 2) / geom.outWidth;
  }

  return layer;
}

export function expandTemplate(template: FrameTemplate, ctx: ExpandContext): ExpandedTemplate {
  const geom = geometryFor(template, ctx);
  const shortEdge = Math.min(ctx.photoWidth, ctx.photoHeight);
  const isOverlay = template.family === "overlay";

  const canvas: CanvasSpec = {
    pad: {
      top: geom.padPx.top / shortEdge,
      right: geom.padPx.right / shortEdge,
      bottom: geom.padPx.bottom / shortEdge,
      left: geom.padPx.left / shortEdge,
    },
    background: normalizeCanvasBackground(template.canvas.background),
    outerRadius: template.canvas.outerRadius ?? 0,
    innerRadius: template.canvas.innerRadius ?? 0,
    scrim: template.canvas.scrim ? normalizeCanvasScrim(template.canvas.scrim) : null,
    vignette: template.canvas.vignette ?? 0,
  };

  const brand: LogoBrand | null = matchBrand(ctx.exif.make, ctx.exif.model);

  let resolvedMarks = 0;
  if (template.family === "dual" && brand) {
    for (const element of template.elements) {
      if (element.type !== "logo") continue;
      if (pickVariant(brand, { variantId: element.variant, kind: element.kind, strict: element.strict })) {
        resolvedMarks += 1;
      }
    }
  }
  const solo = template.family === "dual" && resolvedMarks === 1;

  const offsets = groupOffsets(template, ctx.exif);
  const layers: Layer[] = [];
  const logoRequests: LogoRequest[] = [];

  template.elements.forEach((element, index) => {
    let anchorDef = element.anchor;
    if (solo && element.soloAnchor) anchorDef = { ...anchorDef, ...element.soloAnchor };
    const groupDy = offsets.get(index);
    if (groupDy !== undefined) anchorDef = { ...anchorDef, dy: (anchorDef.dy ?? 0) + groupDy };
    const anchor = resolveAnchor(anchorDef, geom);

    if (element.type === "logo") {
      if (!brand) return;
      const variant = pickVariant(brand, { variantId: element.variant, kind: element.kind, strict: element.strict });
      if (!variant) return;

      const color = resolveLogoColor(variant, element.color ?? null, ctx.logoColor ?? null);
      const heightPx = element.style.size * variant.h * geom.wref;
      const widthPx = heightPx * variant.aspect;

      const inStrip = anchorDef.region === "left" || anchorDef.region === "right";
      const rotation = inStrip && variant.aspect > 1.6 ? 90 : (element.style.rotation ?? 0);

      let centerX = anchor.x;
      if (anchor.align === "left") centerX = anchor.x + widthPx / 2;
      else if (anchor.align === "right") centerX = anchor.x - widthPx / 2;

      logoRequests.push({ brand: brand.id, variant: variant.id, color });
      layers.push(
        createLogoLayer(brand.id, variant.id, {
          color,
          size: widthPx / geom.outWidth,
          x: centerX / geom.outWidth,
          y: anchor.y / geom.outHeight,
          rotation,
          opacity: element.style.opacity ?? 1,
          shadow: isOverlay ? { color: "#000000", opacity: 0.45, blur: 0.005, offsetX: 0, offsetY: 0 } : null,
          fromTemplate: true,
        }),
      );
      return;
    }

    const text = elementText(element, ctx.exif);
    if (!text) return;
    layers.push(buildTextLayer(text, element.style, anchor, geom, ctx, isOverlay));
  });

  return { canvas, layers, logoRequests };
}

type Region = { x: number; y: number; width: number; height: number };

/** Batch all caption samples into a single render. Only overlay text needs
 * a second pass. If the preview is unavailable, keep the light ink. */
export async function expandWithInk(
  template: FrameTemplate,
  ctx: ExpandContext,
  sample: (canvas: CanvasSpec, regions: Region[]) => Promise<number[]>,
): Promise<ExpandedTemplate> {
  const { outWidth, outHeight } = geometryFor(template, ctx);
  const regions: Region[] = [];
  const first = expandTemplate(template, {
    ...ctx,
    sampleLuminance(x, y, width, height) {
      regions.push({ x: x / outWidth, y: y / outHeight, width: width / outWidth, height: height / outHeight });
      return 0.3;
    },
  });
  if (!regions.length) return first;
  try {
    const values = await sample(first.canvas, regions);
    if (values.length !== regions.length || !values.every(Number.isFinite)) return first;
    let index = 0;
    return expandTemplate(template, { ...ctx, sampleLuminance: () => values[index++]! });
  } catch {
    return first;
  }
}
