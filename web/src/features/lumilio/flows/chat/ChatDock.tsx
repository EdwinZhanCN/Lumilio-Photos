import { lazy, Suspense, useEffect } from "react";
import { closeAssistantPanel, useAssistantPanelOpen, usePanelStore } from "../../state/panelStore";

// The renderer, its queries, and the markdown chunk load only once the panel
// has been opened; closed, nothing of the assistant is mounted.
const AssistantPanelView = lazy(() =>
  import("./AssistantPanelView").then((module) => ({ default: module.AssistantPanelView })),
);

/**
 * The assistant panel as a flex sibling of the page content. Place it inside a
 * row next to the content column (`min-w-0 flex-1`): open, it pushes the page;
 * maximised, it takes the whole row; below 1024 px it is a full-screen layer.
 * Closed, it renders nothing and mounts no queries.
 */
export function AssistantPanel() {
  const open = useAssistantPanelOpen();
  const setMaximised = usePanelStore((s) => s.setMaximised);

  // Maximised is for one visit: closing the panel restores its docked width.
  useEffect(() => {
    if (!open) setMaximised(false);
  }, [open, setMaximised]);

  if (!open) return null;
  return (
    <Suspense fallback={null}>
      <AssistantPanelView onClose={closeAssistantPanel} />
    </Suspense>
  );
}

/** The panel's long-standing export name; the shell mounts it as `<ChatDock />`.
 * `variant` is ignored: there is one panel now. */
export function ChatDock(_props: { variant?: "fab" | "embedded" }) {
  return <AssistantPanel />;
}
