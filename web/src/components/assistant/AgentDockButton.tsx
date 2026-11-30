import { Icon, IconButton } from "@lumilio/ui";
import { useDockStore } from "@/lib/assistant";
import { useI18n } from "@/lib/i18n.tsx";

interface AgentDockButtonProps {
  className?: string;
}

/** "Ask the assistant about this photo", drawn over the viewer: opens the panel. */
export function AgentDockButton({ className }: AgentDockButtonProps) {
  const { t } = useI18n();
  const setCollapsed = useDockStore((s) => s.setCollapsed);

  return (
    <IconButton
      onMedia
      label={t("lumilio.viewer.ask", "Ask the assistant about this photo")}
      icon={<Icon name="assistant" />}
      aria-controls="lumilio-chat-dock-panel"
      className={className}
      onClick={() => setCollapsed(false)}
    />
  );
}
