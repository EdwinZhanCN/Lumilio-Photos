// web/'s Duplicates review: the Server's duplicate sets by status (pending,
// merged, dismissed), each with its candidates side by side. Keep one moves
// the others to the Trash of their Repository after a confirmation; Dismiss
// set leaves them all. The sentence says only what the API reports.
import { Image, signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Alert, Badge, Button, Empty, Heading, Spinner } from "lumilio-ui";
import { SegmentedControl } from "lumilio-ui/controls";
import { ConfirmDialog } from "lumilio-ui/overlays";
import { assetUrls } from "../../../lib/assets";
import { formatBytes } from "../../../lib/format";
import { tn } from "../../../lib/i18n";
import { localizeAPIProblem } from "../../../lib/problem";
import { api } from "../../../lib/session";
import { toast } from "../../../lib/toast";

type Status = "pending" | "merged" | "dismissed";
type Member = { asset: { asset_id: string; original_filename?: string; width?: number; height?: number; mime_type?: string; taken_time?: string }; file_size: number; role: "keeper" | "duplicate" | "candidate" };
type Group = { group_id: string; method: "exact" | "phash" | "mixed"; assets: Member[]; asset_count: number; recoverable_bytes: number; status: Status };
type Summary = { pending_groups: number; merged_groups: number; dismissed_groups: number; recoverable_bytes: number };

function DuplicateSet(props: { group: Group; status: Status; onChanged: () => void }) {
  const keeper = signal<string | null>(null);
  const busy = signal(false);
  const trashCount = () => props.group.assets.length - 1;
  const method = () =>
    props.group.method === "exact" ? t("duplicates.method.exact") : props.group.method === "mixed" ? t("duplicates.method.mixed") : t("duplicates.method.phash");
  const keepName = () => props.group.assets.find((member) => member.asset.asset_id === keeper())?.asset.original_filename ?? "";
  async function keep() {
    const id = keeper();
    if (!id) return;
    busy.set(true);
    try {
      const { data, error, response } = await api.POST("/api/v1/duplicates/groups/{id}/merge", { params: { path: { id: props.group.group_id } }, body: { keeper_asset_id: id } as never });
      if (!response.ok) throw error;
      toast(tn("duplicates.keep.done", trashCount(), { size: formatBytes((data as { recovered_bytes?: number } | undefined)?.recovered_bytes ?? 0, 1) }), { tone: "success" });
      props.onChanged();
    } catch (failure) {
      toast(t("duplicates.keep.failed", { message: localizeAPIProblem(failure, t("home.errors.unknown")) }), { tone: "danger" });
    } finally {
      busy.set(false);
      keeper.set(null);
    }
  }
  async function dismiss() {
    busy.set(true);
    try {
      const { error, response } = await api.POST("/api/v1/duplicates/groups/{id}/dismiss", { params: { path: { id: props.group.group_id } } });
      if (!response.ok) throw error;
      toast(t("duplicates.dismiss.done"), { tone: "success" });
      props.onChanged();
    } catch (failure) {
      toast(t("duplicates.dismiss.failed", { message: localizeAPIProblem(failure, t("home.errors.unknown")) }), { tone: "danger" });
    } finally {
      busy.set(false);
    }
  }
  return (
    <View testID={`duplicate-set-${props.group.group_id}`} class="gap-3 rounded-lg border border-border p-4">
      <View class="flex-row items-center gap-2">
        <Text class="flex-1 text-sm font-medium text-fg">{`${method()} · ${tn("duplicates.set.assets", props.group.assets.length)}`}</Text>
        {props.status === "pending" ? <Button size="sm" variant="ghost" label={t("duplicates.dismiss.action")} disabled={busy()} onPress={() => void dismiss()} /> : null}
      </View>
      <View class="flex-row flex-wrap gap-3">
        {props.group.assets.map((member) => {
          const asset = member.asset;
          return (
            <View testID={`duplicate-candidate-${asset.asset_id}`} class="w-52 gap-1.5">
              <View class="h-40 w-52 overflow-hidden rounded-md bg-bg-sunken">
                <Image src={assetUrls.thumbnail(asset.asset_id, "medium")} accessibilityElementsHidden class="h-40 w-52" style={{ objectFit: "contain" }} />
              </View>
              <Text class="text-sm font-medium text-fg">{asset.original_filename ?? asset.asset_id}</Text>
              <Text class="text-xs text-fg-muted">
                {[asset.width && asset.height ? `${asset.width} × ${asset.height}` : "", formatBytes(member.file_size ?? 0, 1), asset.mime_type ?? ""].filter(Boolean).join(" · ")}
              </Text>
              {props.status === "merged" && member.role === "keeper" ? <Badge>{t("duplicates.candidate.kept")}</Badge> : null}
              {props.status === "merged" && member.role === "duplicate" ? <Badge>{t("duplicates.candidate.trashed")}</Badge> : null}
              {props.status === "pending" ? (
                <Button size="sm" label={t("duplicates.keepThis")} disabled={busy()} onPress={() => keeper.set(asset.asset_id)} />
              ) : null}
            </View>
          );
        })}
      </View>
      <ConfirmDialog
        open={keeper() !== null}
        destructive
        title={tn("duplicates.keep.title", trashCount())}
        description={t("duplicates.keep.description", { name: keepName() })}
        confirmLabel={tn("duplicates.keep.confirm", trashCount())}
        cancelLabel={t("common.cancel")}
        onConfirm={() => void keep()}
        onClose={() => keeper.set(null)}
      />
    </View>
  );
}

export function DuplicatesPage() {
  const status = signal<Status>("pending");
  const summary = signal<Summary | null>(null);
  const groups = signal<Group[] | null>(null);
  const failure = signal("");
  async function load() {
    groups.set(null);
    try {
      const [s, g] = await Promise.all([
        api.GET("/api/v1/duplicates/summary", { params: { query: {} } }),
        api.GET("/api/v1/duplicates/groups", { params: { query: { status: status(), limit: 50 } } }),
      ]);
      if (!g.data) throw g.error;
      summary.set((s.data as Summary | undefined) ?? null);
      groups.set(((g.data as { groups?: Group[] }).groups ?? []) as Group[]);
      failure.set("");
    } catch (error) {
      failure.set(t("duplicates.summaryLoadError", { message: localizeAPIProblem(error, t("home.errors.unknown")) }));
    }
  }
  void load();
  const sentence = () => {
    const s = summary();
    if (!s) return "";
    if (status() === "merged") return s.merged_groups ? tn("duplicates.sentence.merged", s.merged_groups) : "";
    if (status() === "dismissed") return s.dismissed_groups ? tn("duplicates.sentence.dismissed", s.dismissed_groups) : "";
    if (!s.pending_groups) return "";
    return s.recoverable_bytes ? tn("duplicates.sentence.free", s.pending_groups, { size: formatBytes(s.recoverable_bytes, 1) }) : tn("duplicates.sentence.found", s.pending_groups);
  };
  return (
    <View class="flex-1 gap-4">
      <View class="flex-row items-center gap-3">
        <Heading level={1}>{t("duplicates.pageTitle")}</Heading>
        <View class="flex-1" />
        <SegmentedControl
          label={t("duplicates.filters.status")}
          value={status()}
          onChange={(value) => {
            status.set(value as Status);
            void load();
          }}
          options={[
            { value: "pending", title: t("duplicates.filters.pending") },
            { value: "merged", title: t("duplicates.filters.merged") },
            { value: "dismissed", title: t("duplicates.filters.dismissed") },
          ]}
        />
      </View>
      {sentence() ? <Text class="text-sm text-fg-muted">{sentence()}</Text> : null}
      {failure() ? (
        <Alert tone="danger" action={<Button size="sm" label={t("common.retry")} onPress={() => void load()} />}>{failure()}</Alert>
      ) : groups() === null ? (
        <Spinner label={t("common.loading")} />
      ) : groups()!.length === 0 ? (
        <Empty icon="duplicates" title={t("duplicates.emptyTitle")} description={t("duplicates.emptyDescription")} />
      ) : (
        <View class="gap-4">
          {groups()!.map((group) => (
            <DuplicateSet group={group} status={status()} onChanged={() => void load()} />
          ))}
        </View>
      )}
    </View>
  );
}
