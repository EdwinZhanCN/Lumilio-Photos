// web/'s Agent panel (first slice): the right-edge <aside> where a
// conversation continues, with every turn and the composer (PromptField, the
// island's: modes and @ mentions too).
import { Scroll, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Heading, Icon, IconButton } from "lumilio-ui";
import { PromptField } from "./Island";
import { TurnView } from "./TurnView";
import { context, panelOpen, turns, viewerHostsPanel } from "./store";

/** `inViewer`: the copy a modal viewer shows; the Shell's copy steps aside meanwhile. */
export function AgentPanel(props: { inViewer?: boolean }) {
  return (
    <>
      {panelOpen() && (props.inViewer || !viewerHostsPanel()) ? (
        <View web={{ element: "aside" }} accessibilityLabel={t("lumilio.dock.title")} class="w-96 gap-3 border-l border-border bg-bg-raised p-4">
          <View class="flex-row items-center gap-2">
            <View class="flex-1">
              <Heading level={2}>{t("lumilio.dock.title")}</Heading>
            </View>
            <IconButton label={t("lumilio.dock.close")} icon={<Icon name="lucide/x" />} onPress={() => panelOpen.set(false)} />
          </View>
          {context().map((item) => (
            <View class="flex-row items-center gap-2 self-start rounded-md bg-bg-sunken px-2 py-1">
              <Text class="text-xs text-fg">{item.label}</Text>
              <IconButton size="sm" label={t("common.remove")} icon={<Icon name="lucide/x" />} onPress={() => context.set(context().filter((other) => other !== item))} />
            </View>
          ))}
          <Scroll class="flex-1">
            <View class="gap-4 pb-2">
              {turns().map((turn) => (
                <TurnView turn={turn} showQuery />
              ))}
            </View>
          </Scroll>
          <PromptField label={() => t("lumilio.input.label")} />
        </View>
      ) : null}
    </>
  );
}
