// web/'s ChangePasswordFlow: the current password, a new one twice; the
// Server changes it and the person signs in again with the new password.
import { signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Alert, Button, Field, Heading } from "lumilio-ui";
import { localizeAPIProblem } from "../../../lib/problem";
import { api } from "../../../lib/session";
import { signOut } from "../state";

export function ChangePasswordPage(props: { navigate: (path: string) => void }) {
  const current = signal("");
  const next = signal("");
  const confirm = signal("");
  const failure = signal("");
  const busy = signal(false);
  const mismatch = () => confirm() !== "" && confirm() !== next();
  async function submit() {
    if (!current() || !next() || mismatch() || busy()) return;
    busy.set(true);
    failure.set("");
    try {
      const { error, response } = await api.PATCH("/api/v1/users/me/password", { body: { current_password: current(), new_password: next() } as never });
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
    <View class="max-w-md gap-4">
      <View class="gap-1">
        <Heading level={1}>{t("auth.changePassword.pageTitle")}</Heading>
        <Text class="text-sm text-fg-muted">{t("auth.changePassword.pageSubtitle")}</Text>
      </View>
      {failure() ? <Alert tone="danger">{failure()}</Alert> : null}
      <Field label={t("auth.changePassword.currentPassword")} hint={t("auth.changePassword.currentPasswordHint")} masked autoComplete="current-password" value={current()} onChange={(value) => current.set(value)} />
      <Field label={t("auth.changePassword.newPassword")} hint={t("auth.changePassword.passwordHint")} masked autoComplete="new-password" maxLength={72} value={next()} onChange={(value) => next.set(value)} />
      <Field
        label={t("auth.changePassword.confirmPassword")}
        masked
        autoComplete="new-password"
        maxLength={72}
        value={confirm()}
        error={mismatch() ? t("auth.changePassword.mismatch") : undefined}
        onChange={(value) => confirm.set(value)}
        onSubmit={() => void submit()}
      />
      <View class="flex-row gap-2">
        <Button variant="primary" label={t("auth.changePassword.submit")} disabled={!current() || !next() || mismatch() || busy()} onPress={() => void submit()} />
        <Button variant="ghost" label={t("auth.changePassword.backToSettings")} onPress={() => props.navigate("/settings/account")} />
      </View>
    </View>
  );
}
