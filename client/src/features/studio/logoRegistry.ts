// Its hex colours are image content colours (contract 6): neutral ink set for logo resolution.
// Pure brand-logo registry and layer helpers for Studio frame templates.
import { LOGO_MANIFEST, LOGO_SVGS } from "./logoAssets.generated";
import type { LogoLayer } from "./layers";

export type LogoVariant = {
  id: string;
  kind: "symbol" | "wordmark";
  file: string;
  aspect: number;
  h: number;
  color?: string;
  colorLocked?: boolean;
};

export type LogoBrand = {
  id: string;
  name: string;
  accent: string;
  variants: LogoVariant[];
};

export type LogoRequest = {
  brand: string;
  variant: string;
  color: string | null;
};

export type ExportLogoAsset = LogoRequest & {
  key: string;
  svg: string;
  aspect: number;
};

const BRANDS: LogoBrand[] = LOGO_MANIFEST.logos.map((brand) => ({
  id: brand.id,
  name: brand.name,
  accent: brand.accent,
  variants: brand.variants.map((variant) => ({ ...variant })),
}));

const BY_ID = new Map<string, LogoBrand>(BRANDS.map((brand) => [brand.id, brand]));

// Preserve manifest key order (e.g. Pentax before Ricoh).
const MATCH_RULES: Array<[needle: string, brandId: string]> = Object.entries(LOGO_MANIFEST.match);

export function allBrands(): readonly LogoBrand[] {
  return BRANDS;
}

export function findBrand(brandId: string): LogoBrand | null {
  return BY_ID.get(brandId) ?? null;
}

export function matchBrand(make: string | undefined, model: string | undefined): LogoBrand | null {
  const haystack = `${make ?? ""} ${model ?? ""}`.toLowerCase();
  if (!haystack.trim()) return null;
  for (const [needle, brandId] of MATCH_RULES) {
    if (haystack.includes(needle)) {
      const brand = BY_ID.get(brandId);
      if (brand) return brand;
    }
  }
  return null;
}

export type VariantQuery = {
  variantId?: string;
  kind?: LogoVariant["kind"];
  strict?: boolean;
};

export function pickVariant(brand: LogoBrand | null, query: VariantQuery = {}): LogoVariant | null {
  if (!brand?.variants.length) return null;
  if (query.variantId) {
    const exact = brand.variants.find((variant) => variant.id === query.variantId);
    if (exact) return exact;
    if (query.strict) return null;
  }
  if (query.kind) {
    const byKind = brand.variants.find((variant) => variant.kind === query.kind);
    if (byKind) return byKind;
    if (query.strict) return null;
  }
  return query.strict ? null : (brand.variants[0] ?? null);
}

const NEUTRAL_INK = new Set(["#141414", "#1a1a1a", "#f4f4f4", "#ffffff", "#000000"]);

export function resolveLogoColor(variant: LogoVariant, templateInk: string | null, userOverride: string | null): string | null {
  if (variant.colorLocked) return null;
  if (userOverride) return userOverride;
  if (variant.color && (!templateInk || NEUTRAL_INK.has(templateInk.toLowerCase()))) return variant.color;
  return templateInk;
}

export function logoKey(brand: string, variant: string, color: string | null): string {
  return `${brand}:${variant}:${color ?? "original"}`;
}

export function logoKeyForLayer(layer: Pick<LogoLayer, "brand" | "variant" | "color">): string {
  return logoKey(layer.brand, layer.variant, layer.color);
}

export function resolveLogoVariantForLayer(layer: Pick<LogoLayer, "brand" | "variant">): { variant: LogoVariant; svg: string } | null {
  const brand = findBrand(layer.brand);
  const variant = pickVariant(brand, { variantId: layer.variant, strict: true });
  if (!variant) return null;
  const svg = LOGO_SVGS[variant.file];
  return svg ? { variant, svg } : null;
}

export function logoDataUri(svg: string): string {
  return "data:image/svg+xml;utf8," + encodeURIComponent(svg);
}

export function collectExportLogos(layers: readonly { type: string }[]): ExportLogoAsset[] {
  const unique = new Map<string, ExportLogoAsset>();
  for (const raw of layers) {
    if (raw.type !== "logo") continue;
    const layer = raw as LogoLayer;
    const key = logoKeyForLayer(layer);
    if (unique.has(key)) continue;
    const resolved = resolveLogoVariantForLayer(layer);
    if (!resolved) continue;
    unique.set(key, {
      key,
      brand: layer.brand,
      variant: layer.variant,
      color: layer.color,
      svg: resolved.svg,
      aspect: resolved.variant.aspect,
    });
  }
  return Array.from(unique.values());
}
