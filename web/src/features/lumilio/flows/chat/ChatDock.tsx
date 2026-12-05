import { lazy, Suspense, useEffect } from "react";
import { closeAgentPanel, useAgentPanelOpen, usePanelStore } from "../../state/panelStore";

// The renderer, its queries, and the markdown chunk load only once the panel
// has been opened; closed, nothing of the agent is mounted.
const AgentPanelView = lazy(() =>
  import("./AgentPanelView").then((module) => ({ default: module.AgentPanelView })),
);

/**
 * The agent panel as a right-edge drawer over the viewport: opening, resizing,
 * or maximising it never changes the main view's width. Below 1024 px it is a
 * full-screen dialog. Closed, it renders nothing and mounts no queries.
 */
export function AgentPanel() {
  const open = useAgentPanelOpen();
  const setMaximised = usePanelStore((s) => s.setMaximised);

  // Maximised is for one visit: closing the panel restores its docked width.
  useEffect(() => {
    if (!open) setMaximised(false);
  }, [open, setMaximised]);

  if (!open) return null;
  return (
    <Suspense fallback={null}>
      <AgentPanelView onClose={closeAgentPanel} />
    </Suspense>
  );
}

/** The panel's long-standing export name; the shell mounts it as `<ChatDock />`. */
export function ChatDock() {
  return <AgentPanel />;
}
