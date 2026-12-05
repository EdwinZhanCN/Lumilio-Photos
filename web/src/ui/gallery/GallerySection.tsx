import type { ReactNode } from "react";

/** One titled block of the gallery; `Specimen` rows sit inside it. */
export function GallerySection({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section className="flex flex-col gap-4 border-t border-border py-8">
      <h2 className="text-title">{title}</h2>
      {children}
    </section>
  );
}

/** A labelled row of one primitive in several variants or states. */
export function Specimen({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex flex-col gap-2">
      <span className="text-label text-fg-subtle">{label}</span>
      <div className="flex flex-wrap items-center gap-3">{children}</div>
    </div>
  );
}
