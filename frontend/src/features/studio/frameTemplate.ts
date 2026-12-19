// Copied from web/src/features/studio/modules/frame/frameTemplate.ts (contract 1).
// Declarative frame template schema; units are fractions of photo width.

import type { TranslationKey } from "nsh/i18n";
import type { CanvasBackground, CanvasPad, CanvasScrim } from "./canvasSpec";
import type { FrameFontRole } from "./fonts";
import type { ExifField } from "./frameExif";

export type TemplateFamily = "bar" | "margin" | "editorial" | "overlay" | "dual" | "vertical";

export type TemplateCanvas = {
  pad?: Partial<CanvasPad>;
  background: CanvasBackground;
  scrim?: CanvasScrim;
  outerRadius?: number;
  innerRadius?: number;
  vignette?: number;
};

export type TemplateAnchor = {
  region: "top" | "bottom" | "left" | "right" | "full";
  h: "left" | "center" | "right";
  v: "top" | "center" | "bottom" | number;
  inset?: number;
  dx?: number;
  dy?: number;
};

export type TemplateTextStyle = {
  font: FrameFontRole;
  weight?: number;
  italic?: boolean;
  size: number;
  color?: string;
  tracking?: number;
  opacity?: number;
  rotation?: number;
};

export type TemplateLogoStyle = {
  size: number;
  opacity?: number;
  rotation?: number;
};

type ElementBase = {
  anchor: TemplateAnchor;
  group?: string;
  soloAnchor?: Partial<TemplateAnchor>;
};

export type TemplateTextElement = ElementBase & {
  type: "text";
  content: string;
  style: TemplateTextStyle;
};

export type TemplateExifElement = ElementBase & {
  type: "exif";
  fields: ExifField[];
  labeled?: boolean;
  separator?: string;
  style: TemplateTextStyle;
};

export type TemplateLogoElement = ElementBase & {
  type: "logo";
  variant?: string;
  kind?: "symbol" | "wordmark";
  strict?: boolean;
  color?: string;
  style: TemplateLogoStyle;
};

export type TemplateElement = TemplateTextElement | TemplateExifElement | TemplateLogoElement;

export type FrameTemplate = {
  id: string;
  nameKey: Extract<TranslationKey, `studio.frame.template.${string}`>;
  defaultName: string;
  family: TemplateFamily;
  canvas: TemplateCanvas;
  elements: TemplateElement[];
};
