import { Icon, IconButton } from "@lumilio/ui";
import { useI18n } from "@/lib/i18n.tsx";
import { useDockStore } from "@/lib/assistant";

/** The top-bar toggle for the assistant panel. It carries the tier-one
 * assistant glyph and `pressed` while the panel is open, and nothing else:
 * no badge, no dot, no colour, whatever the assistant's state. */
export function AgentDockLauncher() {
  const { t } = useI18n();
  const open = useDockStore((state) => state.collapsedOverride === false);
  const setCollapsed = useDockStore((state) => state.setCollapsed);

  return (
    <IconButton
      label={t("lumilio.dock.title", "Assistant")}
      icon={<Icon name="assistant" />}
      pressed={open}
      aria-controls="lumilio-chat-dock-panel"
      onClick={() => setCollapsed(open ? true : false)}
    />
  );
}
