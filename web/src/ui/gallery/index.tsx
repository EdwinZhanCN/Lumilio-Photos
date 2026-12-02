import { useState } from "react";
import { AgentIslandGallery } from "./agent-island/AgentIslandGallery";
import { ButtonGallery } from "./ButtonGallery";
import { DisplayGallery } from "./DisplayGallery";
import { FormGallery } from "./FormGallery";
import { GallerySection } from "./GallerySection";
import { IconGallery } from "./IconGallery";
import { OverlayGallery } from "./OverlayGallery";

/**
 * The DEV-only gallery (`/__ui`): every primitive in every variant and state.
 * It is the review surface that replaces Storybook and is
 * absent from the production build.
 */
export default function UiGallery() {
  const [theme, setTheme] = useState<"light" | "dark">(
    document.documentElement.dataset.theme === "dark" ? "dark" : "light",
  );
  return (
    <div data-theme={theme} className="min-h-screen bg-bg text-fg">
      <div className="mx-auto flex max-w-5xl flex-col px-6 py-8">
        <header className="flex items-end justify-between gap-4 pb-6">
          <div>
            <span className="text-label text-fg-subtle">@lumilio/ui</span>
            <h1 className="text-page">Gallery</h1>
          </div>
          <button
            type="button"
            className="h-8 rounded-md border border-border-strong px-3 text-body font-medium"
            onClick={() => setTheme(theme === "light" ? "dark" : "light")}
          >
            {theme === "light" ? "Dark" : "Light"}
          </button>
        </header>
        <GallerySection title="Agent Island">
          <AgentIslandGallery />
        </GallerySection>
        <ButtonGallery />
        <OverlayGallery />
        <FormGallery />
        <DisplayGallery />
        <IconGallery />
      </div>
    </div>
  );
}
