// The panel beside the map for what was chosen on it: one asset, with what
// Lumi found in it and what it sits beside, and the subject whose name can be
// put right.
import { Image, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Button, InlineEdit, LabelText, Pressable, Skeleton } from "lumilio-ui";
import type { components } from "lumilio-api";
import { DefinitionList } from "../../../../components/ledger";
import { SidePanel } from "../../../../components/page";
import { assetUrls } from "../../../../lib/assets";
import { localizeAPIProblem } from "../../../../lib/problem";
import { toast } from "../../../../lib/toast";
import type { Finding } from "./data";
import type { Region } from "./regions";

type Correction = components["schemas"]["UpdateLumenRegionRequestDTO"];
export type Correct = (id: string, change: Correction) => Promise<void>;

/** A subject's name, and whether it shows. Another subject has an editor of its own: what was typed for one never goes to another. */
export function SubjectName(props: { region: Region; correct: Correct }) {
  return (
    <Each of={[props.region]} key={(region) => region.id}>
      {(region) => <NameEditor region={region()} correct={props.correct} />}
    </Each>
  );
}

function NameEditor(props: { region: Region; correct: Correct }) {
  const failed = (error: unknown) => localizeAPIProblem(error, t("monitor.lumen.subject.failed"));
  return (
    <View class="gap-2">
      <InlineEdit
        label={t("monitor.lumen.subject.nameLabel")}
        value={props.region.name ?? ""}
        placeholder={props.region.given ?? t("monitor.lumen.subject.unnamed")}
        // Without the user's own name the region has Lumi's again.
        validate={(next) => (next.trim() || props.region.given ? null : t("monitor.lumen.subject.nameEmpty"))}
        onCommit={(next) =>
          props.correct(props.region.id, { name: next.trim() }).catch((error) => {
            throw new Error(failed(error));
          })
        }
      />
      <If when={props.region.name}>
        <View class="flex-row">
          <Button
            size="sm"
            label={props.region.hidden ? t("monitor.lumen.subject.show") : t("monitor.lumen.subject.hide")}
            onPress={() => void props.correct(props.region.id, { hidden: !props.region.hidden }).catch((error) => toast(failed(error)))}
          />
        </View>
      </If>
    </View>
  );
}

/** `found` is undefined while it is read. */
export function AssetPanel(props: { id: string; found: Finding | undefined; region: Region | null; stacked: boolean; correct: Correct; onBack: () => void; onSelect: (id: string) => void }) {
  const detail = () => (props.found === "failed" ? null : props.found);
  const name = () => detail()?.name || t("monitor.lumen.asset.unnamed");
  const neighbours = () => detail()?.neighbours ?? [];
  /** Only what there is: an asset without people or text says nothing of them. */
  const findings = () =>
    [
      { label: t("monitor.lumen.asset.faces"), value: detail()?.faces },
      { label: t("monitor.lumen.asset.text"), value: detail()?.text },
      { label: t("monitor.lumen.asset.species"), value: detail()?.species.join(", ") },
    ].filter(({ value }) => value);
  return (
    <SidePanel width={240} stacked={props.stacked} label={name()}>
      <View class="gap-3 pt-4">
        <View class="flex-row">
          <Button size="sm" variant="ghost" leadingIcon="lucide/arrow-left" label={t("monitor.lumen.asset.back")} onPress={props.onBack} />
        </View>
        <Image src={assetUrls.thumbnail(props.id, "medium")} accessibilityLabel={name()} class="rounded-sm bg-bg-sunken" style={{ width: "100%", aspectRatio: 1, objectFit: "contain" }} />
        <If when={props.found !== undefined} else={<Skeleton width={160} height={16} />}>
          <Text class="text-sm font-medium text-fg">{name()}</Text>
          <If when={findings().length > 0} else={<Text class="text-xs text-fg-muted">{props.found === "failed" ? t("monitor.lumen.asset.failed") : t("monitor.lumen.asset.noDetail")}</Text>}>
            <DefinitionList labelWidth={56} items={findings()} />
          </If>
        </If>
        <If when={props.region}>
          {(region) => (
            <View web={{ element: "section" }} class="gap-1">
              <LabelText tone="muted" role="header" accessibilityLevel={3}>
                {t("monitor.lumen.asset.subject")}
              </LabelText>
              <SubjectName region={region()} correct={props.correct} />
            </View>
          )}
        </If>
        <If when={neighbours().length > 0}>
          <View web={{ element: "section" }} class="gap-1.5">
            <LabelText tone="muted" role="header" accessibilityLevel={3}>
              {t("monitor.lumen.asset.beside")}
            </LabelText>
            <View class="flex-row flex-wrap gap-1">
              <Each of={neighbours()} key={(neighbour) => neighbour.asset_id}>
                {(neighbour) => (
                  <Pressable
                    label={neighbour().name || t("monitor.lumen.asset.unnamed")}
                    class="overflow-hidden rounded-sm bg-bg-sunken hover:opacity-90"
                    onPress={() => props.onSelect(neighbour().asset_id)}
                  >
                    <Image src={assetUrls.thumbnail(neighbour().asset_id)} style={{ width: 38, height: 38, objectFit: "cover" }} accessibilityElementsHidden />
                  </Pressable>
                )}
              </Each>
            </View>
          </View>
        </If>
      </View>
    </SidePanel>
  );
}
