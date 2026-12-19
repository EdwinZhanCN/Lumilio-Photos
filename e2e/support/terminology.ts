/**
 * Canonical bilingual product terms (AGENTS.md, "Client copy is
 * extract-then-fill"). They are fixed product vocabulary that
 * `task terminology:check` enforces, not UI copy, so a spec may assert that a
 * translated page uses them.
 */
export const TERMS = {
  storageLocation: { en: "Storage Location", zh: "存储位置" },
  repository: { en: "Repository", zh: "资源库" },
} as const;
