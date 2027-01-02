// The panel beside the map: every subject to choose from, or the chosen one
// with its name, the subjects inside it, what can be done with it, and its
// assets, those that say most about it first.
import { Image, signal, Text, View } from "nsh";
import type { JSX } from "nsh/jsx-runtime";
import { t } from "nsh/i18n";
import { Button, Heading, Icon, IconButton, InlineEdit, LabelText, Link, Pressable } from "lumilio-ui";
import { Menu } from "lumilio-ui/overlays";
import { motion } from "lumilio-ui/motion";
import { assetUrls } from "../../lib/assets";
import { tn } from "../../lib/i18n";
import { localizeAPIProblem } from "../../lib/problem";
import { progressToast, toast } from "../../lib/toast";
import { ShareDialog } from "../share";
import { saveAsAlbum } from "./api";
import type { Correct } from "./data";
import { hiddenRegions, inside, subjects, type Region } from "./regions";

/** Assets shown of a subject; its wall has them all. */
const SHOWN = 60;
/** The most assets a share link holds (the Server's share.MaxAssets). */
const MAX_SHARED = 5000;

export const nameOf = (region: Region) => region.name ?? t("subjects.unnamed");

export function AssetGrid(props: { assets: string[]; onOpen: (asset: string) => void }) {
  return (
    <View role="group" accessibilityLabel={t("subjects.assets")} class="-mx-px flex-row flex-wrap">
      <Each of={props.assets} key={(asset) => asset}>
        {(asset, at) => (
          <View class="w-1/4 p-px" style={{ aspectRatio: 1 }}>
            <Link label={t("subjects.asset", { number: at() + 1 })} feedback="opacity" class="flex-1 bg-bg-sunken" onPress={() => props.onOpen(asset())}>
              <Image src={assetUrls.thumbnail(asset())} style={{ width: "100%", height: "100%", objectFit: "cover" }} accessibilityElementsHidden />
            </Link>
          </View>
        )}
      </Each>
    </View>
  );
}

function SubjectRow(props: { region: Region; cover: string | undefined; count: number; inner: Region[]; onPress: () => void }) {
  const details = () => props.inner.map((region) => region.name).join(t("subjects.comma"));
  return (
    <Pressable
      label={tn("subjects.row", props.count, { name: nameOf(props.region), total: props.count.toLocaleString() })}
      onPress={props.onPress}
      class={`-mx-2 flex-row items-center gap-3 rounded-md px-2 py-1.5 ${motion.colors} hover:bg-hover active:bg-active`}
    >
      <View class="size-11 shrink-0 overflow-hidden rounded-sm bg-bg-sunken">
        <If when={props.cover}>
          <Image src={assetUrls.thumbnail(props.cover!)} style={{ width: "100%", height: "100%", objectFit: "cover" }} accessibilityElementsHidden />
        </If>
      </View>
      <View class="min-w-0 flex-1">
        <Text class={`truncate text-sm font-medium ${props.region.name ? "text-fg" : "text-fg-muted"}`}>{nameOf(props.region)}</Text>
        <If when={details()}>
          <Text class="truncate text-xs text-fg-muted">{details()}</Text>
        </If>
      </View>
      <Text class="shrink-0 tabular-nums text-sm text-fg-muted">{props.count.toLocaleString()}</Text>
    </Pressable>
  );
}

/** Every subject, the largest first; those a person hid at the end. */
export function SubjectList(props: { regions: Region[]; totals: number[]; cover: (region: Region) => string | undefined; onChoose: (region: Region) => void }) {
  // A row stays while its subject does: what it shows is read anew for each revision of the map.
  const row = (region: () => Region) => {
    const at = () => props.regions.indexOf(region());
    return <SubjectRow region={region()} cover={props.cover(region())} count={props.totals[at()] ?? 0} inner={inside(props.regions, at(), props.totals)} onPress={() => props.onChoose(region())} />;
  };
  const shown = () => subjects(props.regions, props.totals);
  const hidden = () => hiddenRegions(props.regions, props.totals);
  return (
    <View class="gap-3">
      <View class="flex-row items-baseline gap-2">
        <Heading level={1}>{t("shell.nav.subjects")}</Heading>
        <Text class="tabular-nums text-sm text-fg-muted">{shown().length}</Text>
      </View>
      <View>
        <Each of={shown()} key={(region) => region.id}>
          {row}
        </Each>
      </View>
      <If when={hidden().length > 0}>
        <View role="group" accessibilityLabel={t("subjects.hidden")}>
          <LabelText tone="muted" class="pb-1">
            {t("subjects.hidden")}
          </LabelText>
          <Each of={hidden()} key={(region) => region.id}>
            {row}
          </Each>
        </View>
      </If>
    </View>
  );
}

export function SubjectDetail(props: {
  region: Region;
  /** The region around it that Back goes to; null for all subjects. */
  parent: Region | null;
  inner: Region[];
  /** All its assets. */
  assets: string[];
  correct: Correct;
  onChoose: (region: Region | null) => void;
  onOpen: () => void;
  onOpenAsset: (asset: string) => void;
  navigate: (path: string) => void;
}) {
  const sharing = signal(false);
  const failed = (error: unknown) => localizeAPIProblem(error, t("subjects.correctError"));
  const rename = (next: string) =>
    props.correct(props.region.id, { name: next.trim() }).catch((error) => {
      throw new Error(failed(error));
    });
  const hide = (hidden: boolean) =>
    void props.correct(props.region.id, { hidden }).then(
      () => hidden && toast(t("subjects.hiddenToast"), { tone: "success" }),
      (error) => toast(failed(error), { tone: "danger" }),
    );
  async function save() {
    const name = nameOf(props.region);
    const { assets, navigate } = props;
    const count = signal(0);
    const cancelled = new AbortController();
    const close = progressToast(
      t("subjects.album.saving", { name }),
      () => t("subjects.album.progress", { count: count().toLocaleString(), total: assets.length.toLocaleString() }),
      () => cancelled.abort(),
    );
    try {
      const { id, joined, failed } = await saveAsAlbum(name, assets, count.set, cancelled.signal);
      const whole = joined === assets.length;
      const left = { name, count: joined.toLocaleString(), total: assets.length.toLocaleString() };
      toast(whole ? t("subjects.album.saved", { name }) : t("subjects.album.partly", left), {
        tone: failed > 0 ? "danger" : "success",
        action: { label: t("subjects.open"), onPress: () => navigate(`/collections/${id}`) },
      });
    } catch (error) {
      toast(localizeAPIProblem(error, t("subjects.album.error")), { tone: "danger" });
    } finally {
      close();
    }
  }
  return (
    <View class="gap-3">
      <View class="-ml-2.5 flex-row">
        <Button size="sm" variant="ghost" leadingIcon="lucide/arrow-left" label={props.parent ? nameOf(props.parent) : t("subjects.all")} onPress={() => props.onChoose(props.parent)} />
      </View>
      <View class="flex-row items-center gap-2">
        <View role="header" accessibilityLevel={1} accessibilityLabel={nameOf(props.region)} class="-ml-2 min-w-0 flex-1">
          <InlineEdit
            label={t("subjects.nameLabel")}
            value={props.region.name ?? ""}
            placeholder={props.region.given ?? t("subjects.namePlaceholder")}
            // Without the person's own name the subject has Lumi's again.
            validate={(next) => (next.trim() || props.region.given ? null : t("subjects.nameEmpty"))}
            onCommit={rename}
          />
        </View>
        <Text class="shrink-0 tabular-nums text-sm text-fg-muted">{props.assets.length.toLocaleString()}</Text>
      </View>
      <If when={props.inner.length > 0}>
        <View role="group" accessibilityLabel={t("subjects.inner")} class="flex-row flex-wrap gap-1.5">
          <Each of={props.inner} key={(region) => region.id}>
            {(region) => <Button size="sm" label={region().name!} onPress={() => props.onChoose(region())} />}
          </Each>
        </View>
      </If>
      <View class="flex-row items-center gap-1.5">
        <Button variant="primary" label={t("subjects.open")} onPress={props.onOpen} />
        <Menu
          trigger={<IconButton label={t("common.moreActions")} icon={<Icon name="lucide/ellipsis" />} onPress={() => undefined} />}
          items={[
            { id: "album", label: t("subjects.album.save"), icon: "albums", disabled: props.assets.length === 0 },
            { id: "share", label: t("subjects.share"), icon: "lucide/share-2", disabled: props.assets.length === 0 },
            { id: "hide", label: props.region.hidden ? t("subjects.show") : t("subjects.hide"), icon: props.region.hidden ? "lucide/eye" : "lucide/eye-off" },
          ]}
          onSelect={(id) => {
            if (id === "album") void save();
            else if (id === "share" && props.assets.length > MAX_SHARED) toast(t("subjects.shareLimit", { limit: MAX_SHARED.toLocaleString() }), { tone: "danger" });
            else if (id === "share") sharing.set(true);
            else hide(!props.region.hidden);
          }}
        />
      </View>
      <AssetGrid assets={props.assets.slice(0, SHOWN)} onOpen={props.onOpenAsset} />
      <If when={props.assets.length > SHOWN}>
        <View class="flex-row">
          <Button size="sm" variant="ghost" label={t("subjects.openAll", { total: props.assets.length.toLocaleString() })} onPress={props.onOpen} />
        </View>
      </If>
      <If when={sharing()}>
        <ShareDialog source={{ kind: "asset_snapshot", assetIds: props.assets }} defaultTitle={nameOf(props.region)} onClose={() => sharing.set(false)} />
      </If>
    </View>
  );
}

/** The panel's words and assets while Lumi has read too few to tell subjects apart. */
export function NoSubjects(props: { assets: string[]; children: JSX.Element; onOpenAsset: (asset: string) => void }) {
  return (
    <View class="gap-3">
      <Heading level={1}>{t("shell.nav.subjects")}</Heading>
      <Text class="text-sm text-fg-muted">{props.children}</Text>
      <AssetGrid assets={props.assets} onOpen={props.onOpenAsset} />
    </View>
  );
}
