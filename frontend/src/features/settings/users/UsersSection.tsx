// web/'s Users settings (administrators): the user directory, and a user's
// dialog to change their username, display name, role and whether they may
// sign in, or to reset their access (a temporary password, every MFA factor
// cleared). Not yet here: the avatar picker.
import { signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Alert, Badge, Button, Field, Heading, Spinner } from "lumilio-ui";
import { RadioList, Switch } from "lumilio-ui/controls";
import { ConfirmDialog, Dialog } from "lumilio-ui/overlays";
import { effectiveLanguage } from "../../../lib/preferences";
import { localizeAPIProblem } from "../../../lib/problem";
import { api } from "../../../lib/session";
import { toast } from "../../../lib/toast";
import { user as currentUser } from "../../auth";

type User = { user_id: number; username: string; display_name: string; role: string; is_active: boolean; last_login?: string; created_at: string; avatar_asset_id?: string };

const when = (value?: string) => (value ? new Intl.DateTimeFormat(effectiveLanguage(), { dateStyle: "medium", timeStyle: "short" }).format(new Date(value)) : t("settings.users.neverLoggedIn"));

function UserDialog(props: { user: User; onClose: () => void; onSaved: () => void }) {
  const username = signal(props.user.username);
  const displayName = signal(props.user.display_name ?? "");
  const role = signal(props.user.role === "admin" ? "admin" : "user");
  const active = signal(props.user.is_active);
  const failure = signal("");
  const busy = signal(false);
  const confirming = signal(false);
  const temporary = signal("");
  const self = () => currentUser()?.user_id === props.user.user_id;
  const name = () => props.user.display_name || props.user.username;
  const dirty = () => username() !== props.user.username || displayName() !== (props.user.display_name ?? "") || role() !== props.user.role || active() !== props.user.is_active;
  async function save() {
    busy.set(true);
    failure.set("");
    try {
      const { error, response } = await api.PATCH("/api/v1/users/{id}", {
        params: { path: { id: props.user.user_id } },
        body: { username: username(), display_name: displayName(), avatar_asset_id: props.user.avatar_asset_id ?? "", role: role(), is_active: active() } as never,
      });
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
    try {
      const { data, error, response } = await api.POST("/api/v1/users/{id}/reset-access", { params: { path: { id: props.user.user_id } } } as never);
      const password = (data as { temporary_password?: string } | undefined)?.temporary_password;
      if (!response.ok || !password) throw error;
      temporary.set(password);
    } catch (error) {
      failure.set(localizeAPIProblem(error, t("settings.users.resetAccessError")));
    }
  }
  return (
    <>
      <Dialog
        open
        title={name()}
        onClose={props.onClose}
        footer={
          <View class="flex-row gap-2">
            <Button variant="ghost" label={t("common.cancel")} onPress={props.onClose} />
            <Button variant="primary" label={t("settings.users.save")} disabled={!dirty() || busy()} onPress={() => void save()} />
          </View>
        }
      >
        <View class="gap-3">
          {failure() ? <Alert tone="danger">{failure()}</Alert> : null}
          <Field label={t("settings.users.username")} value={username()} onChange={(value) => username.set(value)} />
          <Field label={t("settings.users.displayName")} maxLength={64} value={displayName()} onChange={(value) => displayName.set(value)} />
          <RadioList
            label={t("settings.users.role")}
            value={role()}
            onChange={(value) => role.set(value)}
            options={[
              { value: "user", title: t("settings.users.roleUser") },
              { value: "admin", title: t("settings.users.roleAdmin") },
            ]}
          />
          <View class="gap-0.5">
            <Switch label={t("settings.users.active")} checked={active()} disabled={self()} onChange={(value) => active.set(value)} />
            <Text class="text-xs text-fg-muted">{t("settings.users.activeHint")}</Text>
          </View>
          <Text class="text-xs text-fg-muted">{`${t("settings.users.lastSignIn")}: ${when(props.user.last_login)}`}</Text>
          {!self() ? (
            <View class="gap-2 border-t border-border pt-3">
              <Text class="text-sm font-medium text-fg">{t("settings.users.resetAccessTitle")}</Text>
              <Button size="sm" variant="danger" label={t("settings.users.resetAccess")} onPress={() => confirming.set(true)} />
              {temporary() ? (
                <Alert tone="warning" title={t("settings.users.resetAccessPanelTitle")}>
                  {`${t("settings.users.resetAccessPanelBody")} ${temporary()}`}
                </Alert>
              ) : null}
            </View>
          ) : null}
        </View>
      </Dialog>
      <ConfirmDialog
        open={confirming()}
        destructive
        title={t("settings.users.resetAccessConfirmTitle", { name: name() })}
        description={t("settings.users.resetAccessHint")}
        confirmLabel={t("settings.users.resetAccessConfirm", { name: name() })}
        cancelLabel={t("common.cancel")}
        onConfirm={() => void resetAccess()}
        onClose={() => confirming.set(false)}
      />
    </>
  );
}

export function UsersSection() {
  const users = signal<User[] | null>(null);
  const failure = signal("");
  const selected = signal<User | null>(null);
  const load = () =>
    void api.GET("/api/v1/users", { params: { query: { limit: 100, offset: 0 } } } as never).then(
      ({ data, error }) => (data ? users.set(((data as { users?: User[] }).users ?? []) as User[]) : failure.set(localizeAPIProblem(error, t("settings.users.loadError")))),
      (error) => failure.set(localizeAPIProblem(error, t("settings.users.loadError"))),
    );
  load();
  return (
    <View class="gap-4">
      <Heading level={1}>{t("settings.nav.users")}</Heading>
      {failure() ? (
        <Alert tone="danger" action={<Button size="sm" label={t("common.retry")} onPress={load} />}>{failure()}</Alert>
      ) : users() === null ? (
        <Spinner label={t("common.loading")} />
      ) : (
        <View role="table" accessibilityLabel={t("settings.users.listTitle")} class="overflow-hidden rounded-lg border border-border">
          <View role="row" class="flex-row items-center gap-4 bg-bg-sunken px-3.5 py-2">
            <View role="columnheader" class="min-w-0 flex-1"><Text class="text-xs text-fg-subtle">{t("settings.users.nameColumn")}</Text></View>
            <View role="columnheader" class="w-24"><Text class="text-xs text-fg-subtle">{t("settings.users.role")}</Text></View>
            <View role="columnheader" class="w-24"><Text class="text-xs text-fg-subtle">{t("settings.users.status")}</Text></View>
            <View role="columnheader" class="w-44"><Text class="text-xs text-fg-subtle">{t("settings.users.lastSignIn")}</Text></View>
          </View>
          {users()!.map((entry) => (
            <View role="row" accessibilityLabel={entry.display_name || entry.username} onPress={() => selected.set(entry)} class="flex-row items-center gap-4 border-t border-border px-3.5 py-2.5">
              <View role="cell" class="min-w-0 flex-1">
                <Text class="text-sm font-medium text-fg">{entry.display_name || entry.username}</Text>
                <Text class="text-xs text-fg-muted">{entry.username}</Text>
              </View>
              <View role="cell" class="w-24"><Text class="text-sm text-fg">{entry.role === "admin" ? t("settings.users.roleAdmin") : t("settings.users.roleUser")}</Text></View>
              <View role="cell" class="w-24"><Badge>{entry.is_active ? t("settings.users.active") : t("settings.users.inactive")}</Badge></View>
              <View role="cell" class="w-44"><Text class="text-sm text-fg-muted">{when(entry.last_login)}</Text></View>
            </View>
          ))}
        </View>
      )}
      {selected() ? <UserDialog user={selected()!} onClose={() => selected.set(null)} onSaved={load} /> : null}
    </View>
  );
}
