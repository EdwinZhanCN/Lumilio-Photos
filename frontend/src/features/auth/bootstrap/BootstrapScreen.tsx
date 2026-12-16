// First-run setup (web/src/features/auth/flows/bootstrap on nsh). Four
// numbered steps: the account, where photographs are kept, optional two-factor
// security, and the first photographs. Loaded with import(): it uses the
// controls part, which a normal sign-in does not need (P8).
import { Image, signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Button, Field, Heading } from "lumilio-ui";
import { Checkbox, SegmentedControl } from "lumilio-ui/controls";
import { localizeAPIProblem } from "../../../lib/problem";
import { effectiveLanguage, region, setLanguagePreference, setRegionPreference, type Language } from "../../../lib/preferences";
import { PrimarySetupPanel } from "../primary/PrimarySetupPanel";
import { qrSource } from "../qr";
import { beginTotp, createAdminPasskey, enableTotp, passkeySupported, registerAdmin, type TotpSetup } from "./flow";

type Step = "credentials" | "storage" | "totp" | "passkey" | "recovery" | "photos";
const numberOf: Record<Step, number> = { credentials: 1, storage: 2, totp: 3, passkey: 3, recovery: 3, photos: 4 };

function Shell(props: { step: Step; title: string; description?: string; children: unknown }) {
  return (
    <View web={{ element: "main" }} class="w-full max-w-lg gap-4 self-center p-6">
      <Text class="text-xs text-fg-subtle">{`${numberOf[props.step]} / 4`}</Text>
      <Heading level={1}>{props.title}</Heading>
      {props.description ? <Text class="text-sm text-fg-muted">{props.description}</Text> : null}
      {props.children as never}
    </View>
  );
}

export function BootstrapScreen(props: { onFinished: () => void }) {
  const step = signal<Step>("credentials");
  const username = signal("");
  const password = signal("");
  const confirm = signal("");
  const error = signal("");
  const busy = signal(false);
  const totp = signal<TotpSetup | null>(null);
  const showKey = signal(false);
  const code = signal("");
  const passkeyCode = signal("");
  const codes = signal<string[]>([]);
  const saved = signal(false);
  let passkeys = false;

  async function run(action: () => Promise<void>, fallback: string) {
    if (busy()) return;
    busy.set(true);
    error.set("");
    try {
      await action();
    } catch (failure) {
      error.set(localizeAPIProblem(failure, fallback));
    } finally {
      busy.set(false);
    }
  }

  const submitAccount = () =>
    run(async () => {
      if (password() !== confirm()) throw new Error("mismatch");
      // The account exists once registered: a retry restarts only TOTP setup.
      if (!totp()) {
        if (step() === "credentials" && !username()) return;
        await registerAdmin(username(), password());
      }
      totp.set(await beginTotp(password()));
      passkeys = await passkeySupported().catch(() => false);
      step.set("storage");
    }, password() !== confirm() ? t("auth.register.confirmPasswordHint") : t("auth.register.startError"));

  const submitTotp = () =>
    run(async () => {
      codes.set(await enableTotp(totp()!, code()));
      step.set(passkeys ? "passkey" : "recovery");
    }, t("auth.register.totpSetupCompleteError"));

  const submitPasskey = () =>
    run(async () => {
      await createAdminPasskey(password(), passkeyCode());
      step.set("recovery");
    }, t("auth.register.passkeyVerifyError"));

  return (
    <View class="flex-1">
      {step() === "credentials" ? (
        <Shell step="credentials" title={t("auth.bootstrap.admin.title")} description={t("auth.bootstrap.admin.subtitle")}>
          <View class="gap-4">
            <Field label={t("auth.register.username")} value={username()} autoComplete="username" autoFocus onChange={(v) => username.set(v.trim().toLowerCase())} />
            <Field label={t("auth.register.password")} value={password()} masked autoComplete="new-password" onChange={(v) => password.set(v)} />
            <Field
              label={t("auth.register.confirmPassword")}
              value={confirm()}
              masked
              autoComplete="new-password"
              error={error() || undefined}
              onChange={(v) => confirm.set(v)}
              onSubmit={() => void submitAccount()}
            />
            <SegmentedControl
              label={t("settings.language")}
              value={effectiveLanguage()}
              options={[{ value: "en", title: "English" }, { value: "zh", title: "中文" }]}
              onChange={(v) => void setLanguagePreference(v as Language)}
            />
            <SegmentedControl
              label={t("settings.region")}
              value={region()}
              options={[{ value: "china", title: t("settings.regionOptions.china") }, { value: "other", title: t("settings.regionOptions.other") }]}
              onChange={(v) => void setRegionPreference(v === "china" ? "china" : "other")}
            />
            <Button variant="primary" label={t("auth.bootstrap.admin.submit")} disabled={busy() || !username() || !password()} onPress={() => void submitAccount()} />
          </View>
        </Shell>
      ) : step() === "storage" ? (
        <Shell step="storage" title={t("auth.bootstrap.repository.title")} description={t("auth.bootstrap.repository.subtitle")}>
          <PrimarySetupPanel variant="bootstrap" onCompleted={() => step.set("totp")} />
        </Shell>
      ) : step() === "totp" ? (
        <Shell step="totp" title={t("auth.bootstrap.totp.title")} description={t("auth.bootstrap.totp.subtitle")}>
          <View class="gap-4">
            <Text class="text-sm text-fg-muted">{t("auth.bootstrap.totp.setup.openAppSub")}</Text>
            {totp() ? (
              <View role="image" accessibilityLabel={t("auth.mfa.qrAlt")} style={{ width: 176, height: 176 }}>
                <Image src={qrSource(totp()!.otpauth_uri)} style={{ width: 176, height: 176 }} />
              </View>
            ) : null}
            <Button variant="ghost" size="sm" label={showKey() ? t("auth.bootstrap.totp.setup.hideKey") : t("auth.bootstrap.totp.setup.showKey")} onPress={() => showKey.set(!showKey())} />
            {showKey() ? <View selectable><Text class="font-mono text-sm text-fg">{totp()?.secret ?? ""}</Text></View> : null}
            <Field
              label={t("auth.bootstrap.totp.setup.enterCode")}
              value={code()}
              inputMode="numeric"
              maxLength={6}
              autoComplete="one-time-code"
              error={error() || undefined}
              onChange={(v) => code.set(v.replace(/\D/g, "").slice(0, 6))}
            />
            <Button variant="primary" label={t("auth.register.verifyAndEnable")} disabled={busy() || code().length < 6} onPress={() => void submitTotp()} />
            <Button variant="ghost" label={t("auth.bootstrap.totp.skip")} disabled={busy()} onPress={() => step.set("photos")} />
          </View>
        </Shell>
      ) : step() === "passkey" ? (
        <Shell step="passkey" title={t("auth.bootstrap.passkey.title")} description={t("auth.bootstrap.passkey.subtitle")}>
          <View class="gap-4">
            <Text class="text-sm text-fg-muted">{t("auth.register.passkeyDescription")}</Text>
            <Field
              label={t("auth.register.passkeySecurityCode")}
              value={passkeyCode()}
              inputMode="numeric"
              maxLength={6}
              error={error() || undefined}
              onChange={(v) => passkeyCode.set(v.replace(/\D/g, "").slice(0, 6))}
            />
            <Button variant="primary" label={t("auth.bootstrap.passkey.action")} disabled={busy() || passkeyCode().length < 6} onPress={() => void submitPasskey()} />
            <Button variant="ghost" label={t("auth.bootstrap.passkey.skip")} disabled={busy()} onPress={() => step.set("recovery")} />
          </View>
        </Shell>
      ) : step() === "recovery" ? (
        <Shell step="recovery" title={t("auth.bootstrap.recovery.title")} description={t("auth.bootstrap.recovery.subtitle")}>
          <View class="gap-4">
            <Text class="text-sm text-warning">{t("auth.bootstrap.recovery.warning")}</Text>
            <View testID="recovery-codes" selectable class="flex-row flex-wrap gap-2 rounded-md bg-bg-sunken p-3">
              {codes().map((value) => <Text class="w-40 font-mono text-sm text-fg">{value}</Text>)}
            </View>
            <Checkbox label={t("auth.bootstrap.recovery.savedConfirm")} checked={saved()} onChange={(v) => saved.set(v)} />
            <Button variant="primary" label={t("auth.bootstrap.recovery.cta")} disabled={!saved()} onPress={() => step.set("photos")} />
          </View>
        </Shell>
      ) : (
        <Shell step="photos" title={t("auth.bootstrap.photos.title")}>
          <View class="gap-4">
            <Text class="text-sm text-fg-muted">{t("auth.bootstrap.photos.body")}</Text>
            <Button variant="primary" label={t("auth.bootstrap.photos.open")} onPress={props.onFinished} />
          </View>
        </Shell>
      )}
    </View>
  );
}
