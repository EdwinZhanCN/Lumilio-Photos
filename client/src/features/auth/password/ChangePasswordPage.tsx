// web/'s ChangePasswordFlow: the current password, a new one twice; the
// Server changes it and the person signs in again with the new password. An
// EntryShell (on the EntryColumn), as every entry page.
import { signal, View } from "nsh";
import { t } from "nsh/i18n";
import { getProblemType } from "lumilio-api";
import { Alert, Button, PasswordInput } from "lumilio-ui";
import { localizeAPIProblem } from "../../../lib/problem";
import { api } from "../../../lib/session";
import { signOut } from "../state";
import { passwordProblem } from "../policy";
import { EntryShell } from "../EntryShell";

export function ChangePasswordPage(props: { navigate: (path: string) => void }) {
  const current = signal("");
  const next = signal("");
  const confirm = signal("");
  const failure = signal("");
  const busy = signal(false);
  const mismatch = () => confirm() !== "" && confirm() !== next();
  // What the Server would refuse is said from the first try to submit on, until it is put right.
  const checked = signal(false);
  const wrong = signal("");
  const currentError = () => (current() && current() === wrong() ? t("auth.changePassword.currentPasswordWrong") : undefined);
  const nextError = () => (checked() && passwordProblem(next())) || undefined;
  async function submit() {
    if (!current() || !next() || !confirm() || mismatch() || busy()) return;
    checked.set(true);
    failure.set("");
    if (nextError()) return;
    busy.set(true);
    failure.set("");
    try {
      const { error, response } = await api.PATCH("/api/v1/users/me/password", { body: { current_password: current(), new_password: next() } as never });
      // The Server refuses the current password with a bare 401.
      if (response.status === 401 && getProblemType(error) === "about:blank") return wrong.set(current());
      if (!response.ok) throw error;
      await signOut();
      props.navigate("/login");
    } catch (error) {
      failure.set(localizeAPIProblem(error, t("auth.changePassword.error")));
    } finally {
      busy.set(false);
    }
  }
  return (
    <EntryShell title={t("auth.changePassword.pageTitle")} description={t("auth.changePassword.pageSubtitle")}>
      <View class="gap-4">
        <PasswordInput
          showPasswordLabel={t("ui.showPassword")}
          hidePasswordLabel={t("ui.hidePassword")}
          label={t("auth.changePassword.currentPassword")}
          hint={t("auth.changePassword.currentPasswordHint")}
          error={currentError()}
          required
          autoComplete="current-password"
          value={current()}
          onChange={(value) => current.set(value)}
        />
        <PasswordInput
          showPasswordLabel={t("ui.showPassword")}
          hidePasswordLabel={t("ui.hidePassword")}
          label={t("auth.changePassword.newPassword")}
          hint={t("auth.changePassword.passwordHint")}
          error={nextError()}
          required
          autoComplete="new-password"
          maxLength={72}
          value={next()}
          onChange={(value) => next.set(value)}
        />
        {/* web/ checks the match when submitting; here the mismatch shows as
            soon as the confirmation differs, and Update waits for it. */}
        <PasswordInput
          showPasswordLabel={t("ui.showPassword")}
          hidePasswordLabel={t("ui.hidePassword")}
          label={t("auth.changePassword.confirmPassword")}
          hint={mismatch() ? undefined : t("auth.changePassword.mismatch")}
          error={mismatch() ? t("auth.changePassword.mismatch") : undefined}
          required
          autoComplete="new-password"
          maxLength={72}
          value={confirm()}
          onChange={(value) => confirm.set(value)}
          onSubmit={() => void submit()}
        />
        <If when={failure()}>
          <Alert tone="danger">{failure()}</Alert>
        </If>
        <Button variant="primary" fullWidth label={t("auth.changePassword.submit")} pending={busy()} disabled={!current() || !next() || !confirm() || mismatch()} onPress={() => void submit()} />
      </View>
      <Button variant="ghost" fullWidth label={t("auth.changePassword.backToSettings")} onPress={() => props.navigate("/settings/account")} />
    </EntryShell>
  );
}
