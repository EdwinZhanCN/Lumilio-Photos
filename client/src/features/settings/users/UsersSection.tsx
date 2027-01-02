// Settings, Users (mirrors web/src/features/settings/flows/users/): a
// LedgerPage with the user directory as a tabular Group (role, state, last
// sign-in as a Timestamp), each row opening the user's dialog. web/'s Users
// settings (administrators): the user directory, and a user's
// dialog to change their username, display name, role and whether they may
// sign in, or to reset their access (a temporary password, every MFA factor
// cleared); below it, the switch that opens registration. Not yet here: the avatar picker.
import { Clipboard, signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Alert, Badge, Button, Field, Skeleton } from "lumilio-ui";
import { Avatar, RadioList, Switch } from "lumilio-ui/controls";
import { LedgerPage, PageHeader, Section } from "../../../components/page";
import { Group, Row, Timestamp } from "../../../components/ledger";
import { assetUrls } from "../../../lib/assets";
import { ConfirmDialog, Dialog } from "lumilio-ui/overlays";
import { localizeAPIProblem } from "../../../lib/problem";
import { api } from "../../../lib/session";
import { toast } from "../../../lib/toast";
import { user as currentUser, usernameProblem } from "../../auth";

type User = { user_id: number; username: string; display_name: string; role: string; is_active: boolean; last_login?: string; created_at: string; avatar_asset_id?: string };

function UserDialog(props: { user: User; onClose: () => void; onSaved: () => void }) {
  const username = signal(props.user.username);
  const displayName = signal(props.user.display_name ?? "");
  const role = signal(props.user.role === "admin" ? "admin" : "user");
  const active = signal(props.user.is_active);
  const failure = signal("");
  const busy = signal(false);
  const confirming = signal(false);
  const resetFailure = signal("");
  const temporary = signal("");
  const copied = signal(false);
  const self = () => currentUser()?.user_id === props.user.user_id;
  const name = () => props.user.display_name || props.user.username;
  const dirty = () => username() !== props.user.username || displayName() !== (props.user.display_name ?? "") || role() !== props.user.role || active() !== props.user.is_active;
  // What the Server would refuse is said from the first try to save on, until it is put right.
  const checked = signal(false);
  const taken = signal("");
  const usernameError = () => (username() && username() === taken() ? t("settings.users.usernameTaken") : checked() ? usernameProblem(username()) : "") || undefined;
  async function save() {
    if (busy()) return;
    failure.set("");
    checked.set(true);
    if (usernameError()) return;
    busy.set(true);
    try {
      const { error, response } = await api.PATCH("/api/v1/users/{id}", {
        params: { path: { id: props.user.user_id } },
        body: { username: username(), display_name: displayName(), avatar_asset_id: props.user.avatar_asset_id ?? "", role: role(), is_active: active() } as never,
      });
      if (response.status === 409) return taken.set(username());
      if (!response.ok) throw error;
      toast(t("settings.users.saved"), { tone: "success" });
      props.onSaved();
      props.onClose();
    } catch (error) {
      failure.set(localizeAPIProblem(error, t("settings.users.saveError")));
    } finally {
      busy.set(false);
    }
  }
  async function resetAccess() {
    resetFailure.set("");
    copied.set(false);
    try {
      const { data, error, response } = await api.POST("/api/v1/users/{id}/reset-access", { params: { path: { id: props.user.user_id } } } as never);
      const password = (data as { temporary_password?: string } | undefined)?.temporary_password;
      if (!response.ok || !password) throw error;
      temporary.set(password);
    } catch (error) {
      resetFailure.set(localizeAPIProblem(error, t("settings.users.resetAccessError")));
      throw error;
    }
  }
  async function copyPassword() {
    if (!temporary()) return;
    try {
      await Clipboard.writeText(temporary());
      copied.set(true);
    } catch {
      copied.set(false);
      failure.set(t("common.copyFailed"));
    }
  }
  return (
    <>
      <Dialog
        open
        title={name()}
        description={`@${props.user.username}`}
        dismissible={!busy()}
        error={failure() || undefined}
        onClose={props.onClose}
        footer={
          <View class="flex-row gap-2">
            <Button variant="secondary" label={t("common.cancel")} disabled={busy()} onPress={props.onClose} />
            <Button variant="primary" label={t("settings.users.save")} pending={busy()} disabled={!dirty() || busy()} onPress={() => void save()} />
          </View>
        }
      >
        <View class="gap-4">
          <Field
            label={t("settings.users.username")}
            hint={t("settings.users.usernameHint")}
            error={usernameError()}
            value={username()}
            disabled={busy()}
            onChange={(value) => username.set(value.trim().toLowerCase())}
          />
          <Field
            label={t("settings.users.displayName")}
            hint={t("settings.users.displayNameHint")}
            maxLength={64}
            value={displayName()}
            disabled={busy()}
            onChange={(value) => displayName.set(value)}
          />
          <RadioList
            label={t("settings.users.role")}
            value={role()}
            disabled={busy()}
            onChange={(value) => role.set(value)}
            options={[
              { value: "user", title: t("settings.users.roleUser") },
              { value: "admin", title: t("settings.users.roleAdmin") },
            ]}
          />
          <View class="gap-0.5">
            <Switch label={t("settings.users.active")} checked={active()} disabled={self() || busy()} onChange={(value) => active.set(value)} />
            <Text class="text-xs text-fg-muted">{t("settings.users.activeHint")}</Text>
          </View>
          <Group>
            <Row name={t("settings.users.lastLogin")} action={<Timestamp value={props.user.last_login} absent={t("settings.users.neverLoggedIn")} />} />
            <Row name={t("settings.users.createdAt")} action={<Timestamp value={props.user.created_at} absent={t("common.notAvailable")} />} />
          </Group>
          <If when={!self()}>
            <View class="gap-2 border-t border-border pt-3">
              <Text class="text-sm font-medium text-fg">{t("settings.users.resetAccessTitle")}</Text>
              <Button
                size="sm"
                variant="danger"
                label={t("settings.users.resetAccess")}
                disabled={busy()}
                onPress={() => {
                  resetFailure.set("");
                  confirming.set(true);
                }}
              />
              <If when={Boolean(temporary())}>
                <Alert
                  tone="warning"
                  title={t("settings.users.resetAccessPanelTitle")}
                  action={<Button size="sm" label={copied() ? t("common.copied") : t("common.copy")} onPress={() => void copyPassword()} />}
                >
                  <View class="gap-1">
                    <Text class="text-sm text-fg">{t("settings.users.resetAccessPanelBody")}</Text>
                    <Text class="font-mono text-xs text-fg">{temporary()}</Text>
                  </View>
                </Alert>
              </If>
            </View>
          </If>
        </View>
      </Dialog>
      <ConfirmDialog
        open={confirming()}
        destructive
        title={t("settings.users.resetAccessConfirmTitle", { name: name() })}
        description={t("settings.users.resetAccessHint")}
        confirmLabel={t("settings.users.resetAccessConfirm", { name: name() })}
        cancelLabel={t("common.cancel")}
        error={resetFailure() || undefined}
        onConfirm={resetAccess}
        onClose={() => confirming.set(false)}
      />
    </>
  );
}

// Whether anyone who reaches the Server may create an account. Off until an
// administrator turns it on; the sign-in screen offers registration with it.
function RegistrationGroup() {
  const open = signal<boolean | null>(null);
  const saving = signal(false);
  const failure = signal("");
  const load = () => {
    failure.set("");
    void api.GET("/api/v1/settings/system", {}).then(
      ({ data, error }) => (data ? open.set(data.registration.open) : failure.set(localizeAPIProblem(error, t("settings.users.registration.loadError")))),
      () => failure.set(t("settings.users.registration.loadError")),
    );
  };
  void Promise.resolve().then(load);
  async function save(next: boolean) {
    saving.set(true);
    failure.set("");
    try {
      const { data, error } = await api.PATCH("/api/v1/settings/system", { body: { registration: { open: next } } });
      if (!data) throw error;
      open.set(data.registration.open);
    } catch (error) {
      failure.set(localizeAPIProblem(error, t("settings.section.saveFailed")));
    } finally {
      saving.set(false);
    }
  }
  const label = () => t("settings.users.registration.label");
  return (
    <Section label={t("settings.users.registration.title")}>
      <View class="gap-3">
        <Group>
          <Row
            name={label()}
            description={t("settings.users.registration.description")}
            action={<Switch hideLabel label={label()} checked={open() ?? false} disabled={open() === null || saving()} onChange={(value) => void save(value)} />}
          />
        </Group>
        <If when={failure()}>
          <Alert tone="danger" action={open() === null ? <Button size="sm" label={t("common.retry")} onPress={load} /> : undefined}>
            {failure()}
          </Alert>
        </If>
      </View>
    </Section>
  );
}

export function UsersSection() {
  const users = signal<User[] | null>(null);
  const failed = signal(false);
  const selected = signal<User | null>(null);
  const load = () =>
    void api.GET("/api/v1/users", { params: { query: { limit: 100, offset: 0 } } } as never).then(
      ({ data }) => (data ? (users.set(((data as { users?: User[] }).users ?? []) as User[]), failed.set(false)) : failed.set(true)),
      () => failed.set(true),
    );
  load();
  const nameOf = (entry: User) => entry.display_name || entry.username;
  return (
    <LedgerPage header={<PageHeader title={t("settings.nav.users")} />}>
      <If when={currentUser()?.role === "admin"} else={<Alert tone="neutral">{t("settings.users.adminOnly")}</Alert>}>
        <Section label={t("settings.users.listTitle")}>
          <If
            when={!failed()}
            else={
              <Alert tone="danger" action={<Button size="sm" label={t("common.retry")} onPress={load} />}>
                {t("settings.users.loadError")}
              </Alert>
            }
          >
            <If
              when={users()}
              else={
                <View accessibilityState={{ busy: true }} class="gap-2">
                  <Skeleton height={44} />
                  <Skeleton height={44} />
                </View>
              }
            >
              {(list) => (
                <If when={list().length > 0} else={<Text class="text-sm text-fg-muted">{t("settings.users.empty")}</Text>}>
                  <Group
                    label={t("settings.users.listTitle")}
                    nameLabel={t("settings.users.nameColumn")}
                    columns={[{ label: t("settings.users.role") }, { label: t("settings.users.status") }, { label: t("settings.users.lastSignIn"), width: 160 }]}
                  >
                    <Each of={list()} key={(entry) => entry.user_id}>
                      {(entry) => (
                        <Row
                          leading={<Avatar name={nameOf(entry())} src={entry().avatar_asset_id ? assetUrls.thumbnail(entry().avatar_asset_id!, "medium") : undefined} size={32} />}
                          name={nameOf(entry())}
                          description={`@${entry().username}`}
                          onPress={() => selected.set(entry())}
                          cells={[
                            <Badge>{entry().role === "admin" ? t("settings.users.roleAdmin") : t("settings.users.roleUser")}</Badge>,
                            entry().is_active ? (
                              <Badge variant="plain" icon="lucide/check">
                                {t("settings.users.active")}
                              </Badge>
                            ) : (
                              <Badge variant="plain" tone="warning" icon="lucide/triangle-alert">
                                {t("settings.users.inactive")}
                              </Badge>
                            ),
                            <Timestamp value={entry().last_login} absent={t("settings.users.neverLoggedIn")} />,
                          ]}
                        />
                      )}
                    </Each>
                  </Group>
                </If>
              )}
            </If>
          </If>
        </Section>
        <RegistrationGroup />
      </If>
      <If when={selected()}>{(entry) => <UserDialog user={entry()} onClose={() => selected.set(null)} onSaved={load} />}</If>
    </LedgerPage>
  );
}
