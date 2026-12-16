// web/'s Account settings (first slice): the profile (display name, saved
// through /users/me/profile; username and role), and Security: Password opens
// the change-password page, the authenticator app and passkeys show their
// state (MFA status); the authenticator's Manage opens web/'s dialog, which
// leads to the two-factor page (/mfa); the passkeys' Manage opens
// PasskeysDialog. The avatar is a photo chosen on the Assets wall (as the
// album cover), saved with the display name; the role's View permissions
// opens PermissionsDialog.
import { Image, signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Alert, Badge, Button, Field, Heading } from "lumilio-ui";
import { Dialog } from "lumilio-ui/overlays";
import { tn } from "../../../lib/i18n";
import { localizeAPIProblem } from "../../../lib/problem";
import { api } from "../../../lib/session";
import { toast } from "../../../lib/toast";
import { loadUser, user } from "../../auth";
import { assetUrls } from "../../../lib/assets";
import { AssetsWall, getBrowseItemAsset } from "../../assets";
import { PasskeysDialog } from "./PasskeysDialog";
import { PermissionsDialog } from "./PermissionsDialog";

type MFAStatus = { totp_enabled: boolean; passkey_count: number; recovery_codes_remaining: number };

function Row(props: { name: string; description?: string; state?: string; action?: () => void; actionLabel?: string; extra?: unknown; leading?: unknown }) {
  return (
    <View class="flex-row items-center gap-3 border-t border-border py-3">
      {props.leading as never}
      <View class="min-w-0 flex-1">
        <Text class="text-sm font-medium text-fg">{props.name}</Text>
        {props.description ? <Text class="text-xs text-fg-muted">{props.description}</Text> : null}
      </View>
      {props.extra as never}
      {props.state ? <Badge>{props.state}</Badge> : null}
      {props.action ? <Button size="sm" variant="secondary" label={props.actionLabel ?? ""} onPress={props.action} /> : null}
    </View>
  );
}

export function AccountSection(props: { navigate: (path: string) => void }) {
  const displayName = signal(user()?.display_name ?? "");
  const avatarId = signal(user()?.avatar_asset_id ?? "");
  const choosingAvatar = signal(false);
  const permissionsOpen = signal(false);
  const failure = signal("");
  const saving = signal(false);
  const mfa = signal<MFAStatus | null>(null);
  const authenticatorOpen = signal(false);
  const passkeysOpen = signal(false);
  const loadMFA = () => void api.GET("/api/v1/auth/mfa", {}).then(({ data }) => mfa.set((data as MFAStatus | undefined) ?? null), () => null);
  loadMFA();
  const dirty = () => displayName().trim() !== (user()?.display_name ?? "") || avatarId() !== (user()?.avatar_asset_id ?? "");
  async function save() {
    saving.set(true);
    failure.set("");
    try {
      const { error, response } = await api.PATCH("/api/v1/users/me/profile", { body: { display_name: displayName().trim(), avatar_asset_id: avatarId() } as never });
      if (!response.ok) throw error;
      await loadUser();
      toast(t("settings.section.saved"), { tone: "success" });
    } catch (error) {
      failure.set(localizeAPIProblem(error, t("settings.account.saveError")));
    } finally {
      saving.set(false);
    }
  }
  return (
    <View class="gap-6">
      <Heading level={1}>{t("settings.nav.account")}</Heading>
      <View class="gap-2">
        <Heading level={2}>{t("settings.account.profileInfo")}</Heading>
        {failure() ? <Alert tone="danger">{failure()}</Alert> : null}
        <View class="flex-row items-end gap-2">
          <View class="w-80">
            <Field label={t("settings.account.displayName")} hint={t("settings.account.displayNameHint")} maxLength={64} value={displayName()} onChange={(value) => displayName.set(value)} onSubmit={() => void save()} />
          </View>
          <Button variant="primary" label={t("common.save")} disabled={!dirty() || saving()} onPress={() => void save()} />
        </View>
        <Row name={t("settings.account.username")} description={user()?.username ?? ""} />
        <Row
          name={t("settings.account.avatarPhoto")}
          leading={
            <View class="size-10 overflow-hidden rounded-full bg-bg-sunken">
              {avatarId() ? <Image src={assetUrls.thumbnail(avatarId(), "medium")} accessibilityElementsHidden class="size-10" style={{ objectFit: "cover" }} /> : null}
            </View>
          }
          extra={avatarId() ? <Button size="sm" variant="ghost" label={t("settings.account.removeAvatar")} onPress={() => avatarId.set("")} /> : null}
          actionLabel={avatarId() ? t("settings.account.changeAvatar") : t("settings.account.chooseAvatar")}
          action={() => choosingAvatar.set(true)}
        />
        <Row
          name={t("settings.account.role")}
          description={user()?.role === "admin" ? t("settings.users.roleAdmin") : t("settings.users.roleUser")}
          extra={(user()?.permissions ?? []).length > 0 ? <Button size="sm" variant="ghost" label={t("settings.account.viewPermissions")} onPress={() => permissionsOpen.set(true)} /> : null}
        />
        {permissionsOpen() ? (
          <PermissionsDialog
            permissions={user()?.permissions ?? []}
            role={user()?.role === "admin" ? t("settings.users.roleAdmin") : t("settings.users.roleUser")}
            onClose={() => permissionsOpen.set(false)}
          />
        ) : null}
        {choosingAvatar() ? (
          <Dialog open scrollBody={false} title={t("settings.account.avatarPhoto")} onClose={() => choosingAvatar.set(false)} footer={<Button variant="ghost" label={t("common.cancel")} onPress={() => choosingAvatar.set(false)} />}>
            <View class="h-112 w-160">
              <AssetsWall
                query={{ filter: { types: ["PHOTO"] } }}
                onOpen={(browse, tile) => {
                  const item = browse.item(tile);
                  if (!item) return;
                  avatarId.set(getBrowseItemAsset(item).asset_id);
                  choosingAvatar.set(false);
                }}
              />
            </View>
          </Dialog>
        ) : null}
      </View>
      <View class="gap-2">
        <Heading level={2}>{t("settings.account.securityTitle")}</Heading>
        <Row name={t("settings.account.passwordTitle")} actionLabel={t("settings.account.change")} action={() => props.navigate("/change-password")} />
        <Row
          name={t("settings.account.mfa.authenticatorAppTitle")}
          description={mfa()?.totp_enabled ? tn("settings.account.mfa.remainingCodes", mfa()!.recovery_codes_remaining) : undefined}
          state={mfa() ? (mfa()!.totp_enabled ? t("settings.account.mfa.enabledBadge") : t("settings.account.mfa.disabledBadge")) : undefined}
          actionLabel={t("settings.account.manage")}
          action={mfa() ? () => authenticatorOpen.set(true) : undefined}
        />
        <Dialog
          open={authenticatorOpen()}
          onClose={() => authenticatorOpen.set(false)}
          title={t("settings.account.mfa.authenticatorAppTitle")}
          description={mfa()?.totp_enabled ? t("settings.account.mfa.enabledDescription") : t("settings.account.mfa.notConfigured")}
          footer={[
            <Button variant="ghost" label={t("common.cancel")} onPress={() => authenticatorOpen.set(false)} />,
            <Button
              variant={mfa()?.totp_enabled ? "danger" : "primary"}
              label={mfa()?.totp_enabled ? t("settings.account.mfa.disableButton") : t("settings.account.mfa.enableButton")}
              onPress={() => {
                authenticatorOpen.set(false);
                props.navigate(mfa()?.totp_enabled ? "/mfa?action=disable" : "/mfa?mfa=setup");
              }}
            />,
          ]}
        >
          {mfa()?.totp_enabled ? (
            <View class="flex-row gap-3">
              <Text class="w-40 text-sm text-fg-muted">{t("settings.account.mfa.recoveryCodesTitle")}</Text>
              <Text class="text-sm text-fg">{tn("settings.account.mfa.remainingCodes", mfa()!.recovery_codes_remaining)}</Text>
            </View>
          ) : null}
        </Dialog>
        <Row
          name={t("settings.account.mfa.passkeyTitle")}
          state={mfa() ? (mfa()!.passkey_count > 0 ? t("settings.account.mfa.enabledBadge") : t("settings.account.mfa.notEnrolled")) : undefined}
          actionLabel={t("settings.account.manage")}
          action={mfa() ? () => passkeysOpen.set(true) : undefined}
        />
        {passkeysOpen() ? <PasskeysDialog open totpEnabled={mfa()?.totp_enabled ?? false} onClose={() => passkeysOpen.set(false)} onChanged={loadMFA} /> : null}
      </View>
    </View>
  );
}
