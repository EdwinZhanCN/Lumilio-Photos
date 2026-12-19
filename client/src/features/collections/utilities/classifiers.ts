// Copied from web/ (contract 1): the utility views image analysis feeds, by
// the zero-shot tag that marks their assets.
export type UtilityClassifierSlug = "documents" | "receipts" | "illustration";
export const UTILITY_CLASSIFIERS: readonly { slug: UtilityClassifierSlug; tagName: string; icon: "document" | "photo" }[] = [
  { slug: "documents", tagName: "document", icon: "document" },
  { slug: "receipts", tagName: "receipt", icon: "document" },
  { slug: "illustration", tagName: "illustration", icon: "photo" },
];
export const findUtilityClassifier = (slug?: string) => UTILITY_CLASSIFIERS.find((classifier) => classifier.slug === slug);
