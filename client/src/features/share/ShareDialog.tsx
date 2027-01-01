// web/'s ShareLinkCreateModal (behind CreateShareLinkModal and the Event's
// share): the form (title, description, expiry, an optional password,
// download policy), then the link with Copy inside its field. Shared links
// gives the link again; the password is kept as a hash and is not. A failure
// is a line above the buttons.
import { signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Alert, Button, Field, TextArea } from "lumilio-ui";
import { SegmentedControl, Switch } from "lumilio-ui/controls";
import { Dialog } from "lumilio-ui/overlays";
import { tn } from "../../lib/i18n";
import { localizeAPIProblem } from "../../lib/problem";
import { toast } from "../../lib/toast";
import { copyText } from "../../platform/clipboard";
import { connection, localServer, readLocalServer } from "../connection";
import { createShareLink, shareEvent, shareUrls, type CreateShareLinkRequest } from "./api";

const EXPIRY_PRESETS = [7, 30, 90] as const;
/** The bounds of `password` in the contract. */
const PASSWORD_MIN = 6;
const PASSWORD_MAX = 72;

/**
 * The visible label over a control that is not a text field (web/'s Field
 * label), drawn as lumilio-ui's Field draws its own and hidden from
 * assistive technology: the control carries the same name.
 */
function FormLabel(props: { children: string }) {
  return (
    <Text accessibilityElementsHidden class="text-xs font-medium text-fg-muted">
      {props.children}
    </Text>
  );
}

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
  const password = signal("");
  const allowDownload = signal(false);
  const includeOriginals = signal(false);
  const token = signal<string | null>(null);
  const copied = signal(false);
  const failure = signal("");
  const busy = signal(false);
  // Where the link will open.
  if (connection()?.local) void readLocalServer();
  // The contract counts characters, not UTF-16 units.
  const passwordShort = () => password().length > 0 && [...password()].length < PASSWORD_MIN;
  const canSubmit = () => title().trim().length > 0 && !passwordShort() && !busy();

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
        password: password() || undefined,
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
    if (!(await copyText(shareUrls.publicShareUrl(token()!)).catch(() => false))) failure.set(t("share.create.copyError"));
    else {
      copied.set(true);
      toast(t("share.create.copied"), { tone: "success" });
    }
  }

  return (
    <Dialog
      open
      size="sm"
      closeLabel={t("common.close")}
      dismissible={!busy()}
      title={token() ? t("share.create.createdTitle") : t("share.create.title")}
      description={token() ? (password() ? t("share.create.createdPasswordHint") : t("share.create.createdHint")) : undefined}
      onClose={props.onClose}
      footer={
        token() ? (
          <Button variant="primary" label={t("common.done")} onPress={props.onClose} />
        ) : (
          <View class="flex-row gap-2">
            <Button label={t("common.cancel")} disabled={busy()} onPress={props.onClose} />
            <Button variant="primary" label={t("share.create.submit")} pending={busy()} disabled={!canSubmit()} onPress={() => void submit()} />
          </View>
        )
      }
    >
      <View class="gap-4">
        <If when={connection()?.local}>
          <Alert tone="warning">{localServer()?.shared ? t("share.create.localNetworkOnly") : t("share.create.thisComputerOnly")}</Alert>
        </If>
        {token() ? (
          // Read-only by ignoring edits: nsh's Input has no read-only mode.
          <Field
            label={t("share.create.linkLabel")}
            value={shareUrls.publicShareUrl(token()!)}
            onChange={() => undefined}
            trailing={<Button size="sm" variant="ghost" leadingIcon={copied() ? "lucide/check" : "lucide/copy"} label={copied() ? t("common.copied") : t("common.copy")} onPress={() => void copy()} />}
          />
        ) : (
          <View class="gap-4">
            <Field
              label={t("share.create.fields.title.label")}
              placeholder={t("share.create.fields.title.placeholder")}
              value={title()}
              onChange={(value) => title.set(value)}
              onSubmit={() => void submit()}
              required
              autoFocus
            />
            <View class="gap-1.5">
              <FormLabel>{t("share.create.fields.description.label")}</FormLabel>
              <TextArea
                label={t("share.create.fields.description.label")}
                placeholder={t("share.create.fields.description.placeholder")}
                value={description()}
                rows={3}
                onCommit={(value) => description.set(value)}
              />
            </View>
            <View class="gap-1.5">
              <FormLabel>{t("share.create.fields.expiry.label")}</FormLabel>
              <SegmentedControl
                label={t("share.create.fields.expiry.label")}
                value={String(expiresInDays())}
                onChange={(value) => expiresInDays.set(Number(value))}
                options={EXPIRY_PRESETS.map((days) => ({ value: String(days), title: tn("share.create.fields.expiry.days", days) }))}
              />
            </View>
            <Field
              label={t("share.create.fields.password.label")}
              masked
              autoComplete="new-password"
              maxLength={PASSWORD_MAX}
              value={password()}
              onChange={(value) => password.set(value)}
              onSubmit={() => void submit()}
              error={passwordShort() ? t("share.create.fields.password.tooShort") : undefined}
              hint={passwordShort() ? undefined : t("share.create.fields.password.hint")}
            />
            <View class="gap-3 border-t border-border pt-4">
              <Switch label={t("share.create.fields.allowDownload.label")} checked={allowDownload()} onChange={(value) => allowDownload.set(value)} />
              {allowDownload() ? (
                <Switch
                  label={t("share.create.fields.includeOriginals.label")}
                  description={t("share.create.fields.includeOriginals.description")}
                  checked={includeOriginals()}
                  onChange={(value) => includeOriginals.set(value)}
                />
              ) : null}
            </View>
          </View>
        )}
        {/* web/'s error slot: one caption line in `danger` above the buttons. */}
        {failure() ? (
          <Text role="alert" class="text-xs text-danger">
            {failure()}
          </Text>
        ) : null}
      </View>
    </Dialog>
  );
}
