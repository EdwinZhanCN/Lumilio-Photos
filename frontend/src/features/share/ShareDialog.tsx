// web/'s ShareLinkCreateModal for a selection of assets: the form, then the
// one-time link (the Server keeps only an HMAC of the token, so the link is
// shown once).
import { Clipboard, signal, View } from "nsh";
import { t } from "nsh/i18n";
import { Alert, Button, Field, TextArea } from "lumilio-ui";
import { SegmentedControl, Switch } from "lumilio-ui/controls";
import { Dialog } from "lumilio-ui/overlays";
import { tn } from "../../lib/i18n";
import { localizeAPIProblem } from "../../lib/problem";
import { toast } from "../../lib/toast";
import { createShareLink, shareEvent, shareUrls, type CreateShareLinkRequest } from "./api";

const EXPIRY_PRESETS = [7, 30, 90] as const;

export function ShareDialog(props: {
  source:
    | { kind: "asset_snapshot"; assetIds: string[] }
    | { kind: Exclude<CreateShareLinkRequest["source_kind"], "asset_snapshot">; ref: string }
    // An Event's snapshot, through the Event's own share endpoint.
    | { kind: "event"; eventId: string };
  /** The failure shown when the link cannot be made (web/'s errorMessage). */
  errorMessage?: string;
  defaultTitle?: string;
  onClose: () => void;
}) {
  const title = signal(props.defaultTitle ?? "");
  const description = signal("");
  const expiresInDays = signal<number>(30);
  const allowDownload = signal(false);
  const includeOriginals = signal(false);
  const token = signal<string | null>(null);
  const copied = signal(false);
  const failure = signal("");
  const busy = signal(false);
  const canSubmit = () => title().trim().length > 0 && !busy();

  async function submit() {
    if (!canSubmit()) return;
    busy.set(true);
    failure.set("");
    try {
      const source = props.source;
      const common = {
        title: title().trim(),
        description: description().trim() || undefined,
        expires_in_days: expiresInDays(),
        allow_download: allowDownload(),
        include_originals: allowDownload() && includeOriginals(),
      };
      const created =
        source.kind === "event"
          ? await shareEvent(source.eventId, common)
          : await createShareLink({
              ...common,
              source_kind: source.kind,
              source_ref: source.kind === "asset_snapshot" ? undefined : source.ref,
              asset_ids: source.kind === "asset_snapshot" ? source.assetIds : undefined,
            });
      token.set(created.token ?? null);
    } catch (error) {
      failure.set(localizeAPIProblem(error, props.errorMessage ?? t("share.create.error")));
    } finally {
      busy.set(false);
    }
  }
  async function copy() {
    if (!token()) return;
    const result = await Clipboard.writeText(shareUrls.publicShareUrl(token()!)).catch(() => "failed" as const);
    if (result === "failed") failure.set(t("share.create.copyError"));
    else {
      copied.set(true);
      toast(t("share.create.copied"), { tone: "success" });
    }
  }

  return (
    <Dialog
      open
      title={token() ? t("share.create.createdTitle") : t("share.create.title")}
      description={token() ? t("share.create.createdHint") : undefined}
      onClose={props.onClose}
      footer={
        token() ? (
          <Button variant="primary" label={t("common.done")} onPress={props.onClose} />
        ) : (
          <View class="flex-row gap-2">
            <Button variant="ghost" label={t("common.cancel")} onPress={props.onClose} />
            <Button variant="primary" label={t("share.create.submit")} disabled={!canSubmit()} onPress={() => void submit()} />
          </View>
        )
      }
    >
      <View class="gap-4">
        {failure() ? <Alert tone="danger">{failure()}</Alert> : null}
        {token() ? (
          <View class="flex-row items-end gap-2">
            <View class="flex-1">
              {/* Read-only by ignoring edits: nsh's Input has no read-only mode. */}
              <Field label={t("share.create.linkLabel")} value={shareUrls.publicShareUrl(token()!)} onChange={() => undefined} />
            </View>
            <Button size="sm" variant="ghost" leadingIcon={copied() ? "lucide/check" : "lucide/copy"} label={copied() ? t("common.copied") : t("common.copy")} onPress={() => void copy()} />
          </View>
        ) : (
          <View class="gap-4">
            <Field
              label={t("share.create.fields.title.label")}
              placeholder={t("share.create.fields.title.placeholder")}
              value={title()}
              onChange={(value) => title.set(value)}
              onSubmit={() => void submit()}
              autoFocus
            />
            <TextArea
              label={t("share.create.fields.description.label")}
              placeholder={t("share.create.fields.description.placeholder")}
              value={description()}
              rows={3}
              onCommit={(value) => description.set(value)}
            />
            <SegmentedControl
              label={t("share.create.fields.expiry.label")}
              value={String(expiresInDays())}
              onChange={(value) => expiresInDays.set(Number(value))}
              options={EXPIRY_PRESETS.map((days) => ({ value: String(days), title: tn("share.create.fields.expiry.days", days) }))}
            />
            <View class="gap-3 border-t border-border pt-4">
              <Switch label={t("share.create.fields.allowDownload.label")} checked={allowDownload()} onChange={(value) => allowDownload.set(value)} />
              {allowDownload() ? (
                <Switch label={t("share.create.fields.includeOriginals.label")} checked={includeOriginals()} onChange={(value) => includeOriginals.set(value)} />
              ) : null}
            </View>
          </View>
        )}
      </View>
    </Dialog>
  );
}
