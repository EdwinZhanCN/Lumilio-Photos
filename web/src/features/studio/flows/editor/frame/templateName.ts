import type { TFunction } from "i18next";
import type { FrameTemplate } from "../../../modules/frame/frameTemplate";

/**
 * Translates a template's display name. The family heading above the grid
 * already says what kind of frame it is, so the name carries only what
 * distinguishes it within the family.
 *
 * The keys are spelled out as literal `t()` calls rather than resolved from
 * `template.nameKey`, because the extractor works by static analysis: a
 * computed key is invisible to it, and the entry would never reach
 * `translation.json`. Keys there are extract-then-fill and never hand-written,
 * so the call has to be statically visible somewhere — here.
 *
 * Falls back to the template's English `defaultName` for an id with no case,
 * so adding a template can never render a raw key.
 */
export function templateName(t: TFunction, template: FrameTemplate): string {
  switch (template.id) {
    case "bar-id":
      return t("studio.frame.template.barId", { defaultValue: "Model" });
    case "bar-dark":
      return t("studio.frame.template.barDark", { defaultValue: "Dark" });
    case "bar-exif":
      return t("studio.frame.template.barExif", { defaultValue: "Settings" });
    case "bar-full":
      return t("studio.frame.template.barFull", { defaultValue: "Full" });
    case "margin-logo":
      return t("studio.frame.template.marginLogo", { defaultValue: "Centered mark" });
    case "margin-gold":
      return t("studio.frame.template.marginGold", { defaultValue: "Gold" });
    case "border-stack":
      return t("studio.frame.template.borderStack", { defaultValue: "White border" });
    case "gallery-split":
      return t("studio.frame.template.gallerySplit", { defaultValue: "Gallery" });
    case "margin-tb":
      return t("studio.frame.template.marginTopBottom", { defaultValue: "Top and bottom" });
    case "text-margin":
      return t("studio.frame.template.textMargin", { defaultValue: "Model only" });
    case "mag-cover":
      return t("studio.frame.template.magazineCover", { defaultValue: "Magazine cover" });
    case "overlay-exif":
      return t("studio.frame.template.overlayExif", { defaultValue: "Centered" });
    case "overlay-stack":
      return t("studio.frame.template.overlayStack", { defaultValue: "Bottom left" });
    case "overlay-corners":
      return t("studio.frame.template.overlayCorners", { defaultValue: "Corners" });
    case "overlay-top":
      return t("studio.frame.template.overlayTop", { defaultValue: "Top mark" });
    case "overlay-min":
      return t("studio.frame.template.overlayMinimal", { defaultValue: "Settings only" });
    case "corner-logo":
      return t("studio.frame.template.cornerLogo", { defaultValue: "Corner mark" });
    case "dual-stack":
      return t("studio.frame.template.dualStack", { defaultValue: "Centered" });
    case "dual-bar":
      return t("studio.frame.template.dualBar", { defaultValue: "Info bar" });
    case "vbar-right":
      return t("studio.frame.template.verticalRight", { defaultValue: "Right strip" });
    case "vbar-left":
      return t("studio.frame.template.verticalLeft", { defaultValue: "Left strip" });
    case "corner-vert":
      return t("studio.frame.template.cornerVertical", {
        defaultValue: "Wide margin",
      });
    default:
      return template.defaultName;
  }
}
