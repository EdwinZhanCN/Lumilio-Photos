import { Icon, IconButton } from "@lumilio/ui";
import { useDockStore } from "@/lib/agent";
import { useI18n } from "@/lib/i18n.tsx";

interface AgentDockButtonProps {
  className?: string;
}

/** "Ask Lumilio about this asset", drawn over the viewer: opens the panel. */
export function AgentDockButton({ className }: AgentDockButtonProps) {
  const { t } = useI18n();
  const setCollapsed = useDockStore((s) => s.setCollapsed);

  return (
    <IconButton
      onMedia
      label={t("lumilio.viewer.ask", "Ask Lumilio about this asset")}
      icon={<Icon name="ai" />}
      aria-controls="lumilio-chat-dock-panel"
      className={className}
      onClick={() => setCollapsed(false)}
    />
  );
}
