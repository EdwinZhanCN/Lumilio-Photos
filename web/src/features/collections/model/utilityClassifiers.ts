import type { TFunction } from "i18next";
import type { IconName } from "@lumilio/ui";

export type UtilityClassifierSlug = "documents" | "receipts" | "illustration";

export type UtilityClassifierDefinition = {
  slug: UtilityClassifierSlug;
  tagName: "document" | "receipt" | "illustration";
  /** The tier-one noun that stands for this view. */
  icon: IconName;
};

export const UTILITY_CLASSIFIERS: readonly UtilityClassifierDefinition[] = [
  { slug: "documents", tagName: "document", icon: "document" },
  { slug: "receipts", tagName: "receipt", icon: "document" },
  { slug: "illustration", tagName: "illustration", icon: "photo" },
];

export function findUtilityClassifier(slug?: string) {
  return UTILITY_CLASSIFIERS.find((classifier) => classifier.slug === slug);
}

export function getUtilityClassifierTitle(t: TFunction, slug: UtilityClassifierSlug) {
  switch (slug) {
    case "documents":
      return t("collections.utilities.classifiers.documents.title", "Documents");
    case "receipts":
      return t("collections.utilities.classifiers.receipts.title", "Receipts");
    case "illustration":
      return t("collections.utilities.classifiers.illustration.title", "Illustrations");
  }
}
