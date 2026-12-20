// Settings, Account (mirrors web/src/features/settings/flows/account/): a
// LedgerPage with the Profile section (photo, display name, username and
// role, committed through the SaveBar to /users/me/profile) and the Security
// section, whose rows each open a dialog (DESIGN.md): Password leads to the
// change-password page, the authenticator app shows its state and leads to
// enabling or disabling it, Passkeys lists and changes them. The photo is
// chosen on the Assets wall, as an album cover is; the role's View
// permissions opens PermissionsDialog.
import { cleanup, effect, signal, Text, untracked, View } from "nsh";
import { t } from "nsh/i18n";
import { Badge, Button, Field } from "lumilio-ui";
import { Avatar } from "lumilio-ui/controls";
import { Dialog } from "lumilio-ui/overlays";
import { LedgerPage, PageActive, PageHeader, Section } from "../../../components/page";
import { DefinitionList, Group, Row } from "../../../components/ledger";
import { tn } from "../../../lib/i18n";
import { localizeAPIProblem } from "../../../lib/problem";
import { api } from "../../../lib/session";
import { loadUser, user } from "../../auth";
import { assetUrls } from "../../../lib/assets";
import { AssetsWall, getBrowseItemAsset } from "../../assets";
import { SaveBar, savedFlag } from "../SaveBar";
import { PasskeysDialog } from "./PasskeysDialog";
import { passkeySupportMessage, passkeySupportReason, type PasskeySupportReason } from "./passkeySupport";
import { PermissionsDialog } from "./PermissionsDialog";

type MFAStatus = { totp_enabled: boolean; passkey_count: number; recovery_codes_remaining: number };

/** How long a closed dialog may take to report that it went away (its fade is 350 ms on the web). */
const LEAVE_AFTER_MS = 700;

/** web/'s DISPLAY_NAME_MAX_LENGTH. */
const DISPLAY_NAME_MAX_LENGTH = 64;

export function AccountSection(props: { navigate: (path: string) => void }) {
  return (
    <LedgerPage header={<PageHeader title={t("settings.nav.account")} />}>
      <If when={user()} else={<Text class="text-sm text-fg-muted">{t("common.loading")}</Text>}>
        <ProfileSection />
        <SecuritySection navigate={props.navigate} />
      </If>
    </LedgerPage>
  );
}

/** The person's own photo, display name, username and role. */
function ProfileSection() {
  const displayName = signal(user()?.display_name ?? "");
  const avatarId = signal(user()?.avatar_asset_id ?? "");
  const choosingAvatar = signal(false);
  const permissionsOpen = signal(false);
  const failure = signal<string | null>(null);
  const saving = signal(false);
  const justSaved = savedFlag();
  const dirty = () => displayName().trim() !== (user()?.display_name ?? "") || avatarId() !== (user()?.avatar_asset_id ?? "");
  const resolvedName = () => user()?.display_name || user()?.username || "";
  const roleLabel = () => (user()?.role === "admin" ? t("settings.users.roleAdmin") : t("settings.users.roleUser"));
  const edit = (change: () => void) => {
    justSaved.clear();
    change();
  };
  const reset = () => {
    displayName.set(user()?.display_name ?? "");
    avatarId.set(user()?.avatar_asset_id ?? "");
    failure.set(null);
    justSaved.clear();
  };
  async function save() {
    if (!dirty() || saving()) return;
    saving.set(true);
    failure.set(null);
    justSaved.clear();
    try {
      const { error, response } = await api.PATCH("/api/v1/users/me/profile", { body: { display_name: displayName().trim(), avatar_asset_id: avatarId() } as never });
      if (!response.ok) throw error;
      await loadUser();
      justSaved.flash();
    } catch (error) {
      failure.set(localizeAPIProblem(error, t("settings.account.saveError")));
    } finally {
      saving.set(false);
    }
  }
  return (
    <Section label={t("settings.account.profileInfo")} description={t("settings.account.profileInfoHint")}>
      <Group>
        <Row
          leading={<Avatar name={resolvedName()} src={avatarId() ? assetUrls.thumbnail(avatarId(), "medium") : undefined} size={32} />}
          name={resolvedName()}
          description={`@${user()?.username ?? ""}`}
          action={
            <>
              <If when={Boolean(avatarId())}>
                <Button size="sm" variant="ghost" label={t("settings.account.removeAvatar")} onPress={() => edit(() => avatarId.set(""))} />
              </If>
              <Button size="sm" label={avatarId() ? t("settings.account.changeAvatar") : t("settings.account.chooseAvatar")} onPress={() => choosingAvatar.set(true)} />
            </>
          }
        />
        <Row
          name={t("settings.account.displayName")}
          description={t("settings.account.displayNameHint")}
          action={
            <View class="w-56">
              <Field
                size="sm"
                hideLabel
                label={t("settings.account.displayName")}
                maxLength={DISPLAY_NAME_MAX_LENGTH}
                placeholder={user()?.username ?? undefined}
                value={displayName()}
                onChange={(value) => edit(() => displayName.set(value))}
                onSubmit={() => void save()}
              />
            </View>
          }
        />
        <Row name={t("settings.account.username")} action={<Text class="font-mono text-xs text-fg-muted">{user()?.username ?? "—"}</Text>} />
        <Row
          name={t("settings.account.role")}
          action={
            <>
              <If when={(user()?.permissions ?? []).length > 0}>
                <Button size="sm" variant="ghost" label={t("settings.account.viewPermissions")} onPress={() => permissionsOpen.set(true)} />
              </If>
              <Badge>{roleLabel()}</Badge>
            </>
          }
        />
      </Group>
      <SaveBar dirty={dirty()} saving={saving()} saved={justSaved.saved()} localizedError={failure()} onSave={() => void save()} onReset={reset} />
      <If when={permissionsOpen()}>
        <PermissionsDialog permissions={user()?.permissions ?? []} role={roleLabel()} onClose={() => permissionsOpen.set(false)} />
      </If>
      <If when={choosingAvatar()}>
        {/* web/'s AvatarPickerDialog: a large dialog with no footer, the picker in a hairline frame. */}
        <Dialog open size="lg" scrollBody={false} title={t("settings.account.avatarPhoto")} closeLabel={t("common.close")} onClose={() => choosingAvatar.set(false)}>
          <View class="h-112 w-160 max-w-full overflow-hidden rounded-lg border border-border">
            <AssetsWall
              query={{ filter: { types: ["PHOTO"] } }}
              onOpen={(browse, tile) => {
                const item = browse.item(tile);
                if (!item) return;
                edit(() => avatarId.set(getBrowseItemAsset(item).asset_id));
                choosingAvatar.set(false);
              }}
            />
          </View>
        </Dialog>
      </If>
    </Section>
  );
}

/** Password, authenticator app, and passkeys: each row opens its own dialog. */
function SecuritySection(props: { navigate: (path: string) => void }) {
  const mfa = signal<MFAStatus | null>(null);
  const mfaFailed = signal(false);
  const open = signal<"password" | "authenticator" | "passkeys" | null>(null);
  const support = signal<PasskeySupportReason | null>(null);
  const loadMFA = () =>
    void api.GET("/api/v1/auth/mfa", {}).then(
      ({ data, response }) => {
        mfaFailed.set(!response.ok);
        mfa.set((data as MFAStatus | undefined) ?? null);
      },
      () => mfaFailed.set(true),
    );
  // The Shell keeps this page mounted, hidden, while the two-factor page
  // (/mfa) changes the status: read it whenever the page shows, the first
  // time included. The last answer stays on screen until the next arrives.
  const shown = PageActive();
  effect(() => {
    if (shown()) untracked(loadMFA);
  });
  void passkeySupportReason().then(support.set, () => null);
  const loading = () => !mfa() && !mfaFailed();
  const totpEnabled = () => Boolean(mfa()?.totp_enabled);
  const close = () => open.set(null);
  // Both lead into the sign-in screens, which take the whole window. The
  // dialog goes away first and the page changes once it is gone: closed in
  // the moment the Shell hides its page, a dialog could stay behind on the
  // web, unseen but still a dialog. Where no dismissal is reported (nsh's
  // headless runner reports none for a dialog the app closed), the page
  // changes after the fade anyway.
  let leavingTo: string | null = null;
  let fallback: ReturnType<typeof setTimeout> | undefined;
  const closed = () => {
    clearTimeout(fallback);
    const path = leavingTo;
    leavingTo = null;
    if (path) queueMicrotask(() => props.navigate(path));
  };
  const leave = (path: string) => {
    leavingTo = path;
    close();
    fallback = setTimeout(closed, LEAVE_AFTER_MS);
  };
  cleanup(() => clearTimeout(fallback));
  const failedBadge = () => <Badge tone="danger" variant="plain" icon="lucide/triangle-alert">{t("common.error")}</Badge>;
  const enabledBadge = () => <Badge variant="plain" icon="lucide/check">{t("settings.account.mfa.enabledBadge")}</Badge>;
  const quiet = (text: string) => <Text class="text-xs text-fg-muted">{text}</Text>;
  return (
    <Section label={t("settings.account.securityTitle")}>
      <Group>
        <Row
          name={t("settings.account.passwordTitle")}
          description={t("settings.account.passwordDescription")}
          action={<Button size="sm" label={t("settings.account.change")} onPress={() => open.set("password")} />}
        />
        <Row
          name={t("settings.account.mfa.authenticatorAppTitle")}
          description={
            loading()
              ? t("common.loading")
              : mfaFailed()
                ? t("settings.account.mfa.statusLoadError")
                : totpEnabled()
                  ? tn("settings.account.mfa.remainingCodes", mfa()!.recovery_codes_remaining)
                  : t("settings.account.mfa.notConfigured")
          }
          state={mfaFailed() ? failedBadge() : loading() ? null : totpEnabled() ? enabledBadge() : quiet(t("settings.account.mfa.disabledBadge"))}
          action={<Button size="sm" label={t("settings.account.manage")} disabled={loading() || mfaFailed()} onPress={() => open.set("authenticator")} />}
        />
        <Row
          name={t("settings.account.mfa.passkeyTitle")}
          description={
            loading()
              ? t("common.loading")
              : mfaFailed()
                ? t("settings.account.mfa.passkeyLoadError")
                : support()
                  ? passkeySupportMessage(support()!)
                  : t("settings.account.mfa.passkeyDescription")
          }
          state={mfaFailed() ? failedBadge() : loading() ? null : (mfa()?.passkey_count ?? 0) > 0 ? enabledBadge() : quiet(t("settings.account.mfa.notEnrolled"))}
          action={<Button size="sm" label={t("settings.account.manage")} disabled={loading() || mfaFailed()} onPress={() => open.set("passkeys")} />}
        />
      </Group>
      {/* web/'s PasswordDialog: the change happens on the sign-in screens and signs the person out. */}
      <Dialog
        open={open() === "password"}
        size="sm"
        onClose={close}
        onClosed={closed}
        closeLabel={t("common.close")}
        title={t("settings.account.passwordTitle")}
        description={t("settings.account.passwordDescription")}
        footer={
          <>
            <Button label={t("common.cancel")} onPress={close} />
            <Button variant="primary" label={t("settings.account.passwordContinue")} onPress={() => leave("/change-password")} />
          </>
        }
      />
      {/* web/'s AuthenticatorDialog. */}
      <Dialog
        open={open() === "authenticator"}
        size="sm"
        onClose={close}
        onClosed={closed}
        closeLabel={t("common.close")}
        title={t("settings.account.mfa.authenticatorAppTitle")}
        description={totpEnabled() ? t("settings.account.mfa.enabledDescription") : t("settings.account.mfa.notConfigured")}
        footer={
          <>
            <Button label={t("common.cancel")} onPress={close} />
            <Button
              variant={totpEnabled() ? "danger" : "primary"}
              label={totpEnabled() ? t("settings.account.mfa.disableButton") : t("settings.account.mfa.enableButton")}
              disabled={!mfa()}
              onPress={() => leave(totpEnabled() ? "/mfa?action=disable" : "/mfa?mfa=setup")}
            />
          </>
        }
      >
        <If when={totpEnabled()}>
          <DefinitionList
            labelWidth={160}
            items={[{ label: t("settings.account.mfa.recoveryCodesTitle"), value: tn("settings.account.mfa.remainingCodes", mfa()?.recovery_codes_remaining ?? 0) }]}
          />
        </If>
      </Dialog>
      <If when={open() === "passkeys"}>
        <PasskeysDialog
          open
          totpEnabled={totpEnabled()}
          unsupported={support() ? passkeySupportMessage(support()!) : null}
          onClose={close}
          onChanged={loadMFA}
        />
      </If>
    </Section>
  );
}
