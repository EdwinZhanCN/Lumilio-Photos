// The steps registration, first-run setup and the two-factor page share
// (web/'s auth components PasswordStrength, RecoveryCodes, CopyButton,
// AuthQr, TotpSetup and PasskeySetup). They use lumilio-ui/controls, which the
// sign-in screen does not load.
import { Image, signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Alert, Button, type ControlSize } from "lumilio-ui";
import { Checkbox, Progress } from "lumilio-ui/controls";
import { copyText } from "../../platform/clipboard";
import { downloadText } from "../../platform/download";
import { OneTimeCodeInput } from "./EntryShell";
import { qrSource } from "./qr";

/** web/'s estimate (model/passwordStrength.ts). The Server enforces the policy. */
function passwordScore(pw: string): number {
  if (!pw) return 0;
  const checks = [
    pw.length >= 8,
    pw.length >= 12,
    /[a-z]/.test(pw) && /[A-Z]/.test(pw),
    /\d/.test(pw),
    /[^A-Za-z0-9]/.test(pw),
  ];
  return Math.min(4, checks.filter(Boolean).length);
}

const strengthWord = [
  () => t("auth.passwordStrength.tooShort"),
  () => t("auth.passwordStrength.weak"),
  () => t("auth.passwordStrength.fair"),
  () => t("auth.passwordStrength.good"),
  () => t("auth.passwordStrength.strong"),
];

/** A straight bar and a word under a new-password field. Nothing before typing. */
export function PasswordStrength(props: { value: string }) {
  const score = () => passwordScore(props.value);
  return (
    <If when={props.value.length > 0}>
      <View class="flex-row items-center gap-3">
        {/* web/'s ProgressBar: neutral fill on a `border` track. */}
        <View class="flex-1">
          <Progress label={t("auth.passwordStrength.label")} value={score()} max={4} tone="neutral" onSunken />
        </View>
        <Text class="w-16 text-right text-xs text-fg-muted">{strengthWord[score()]()}</Text>
      </View>
    </If>
  );
}

/** Copies `text`, then says so (or that it failed) for 1.6 s, as web/'s CopyButton. */
export function CopyButton(props: { text: string; label?: string; fullWidth?: boolean }) {
  const state = signal<"idle" | "done" | "failed">("idle");
  async function copy() {
    const ok = await copyText(props.text).catch(() => false);
    state.set(ok ? "done" : "failed");
    setTimeout(() => state.set("idle"), 1600);
  }
  return (
    <Button
      variant={props.fullWidth ? "secondary" : "ghost"}
      size={props.fullWidth ? "md" : "sm"}
      fullWidth={props.fullWidth}
      leadingIcon={state() === "done" ? "lucide/check" : "lucide/copy"}
      label={state() === "failed" ? t("common.copyFailed") : state() === "done" ? t("common.copied") : (props.label ?? t("common.copy"))}
      onPress={() => void copy()}
    />
  );
}

/**
 * The codes, a warning in an Alert, Download and Copy all side by side, and
 * one confirmation (a checkbox) before moving on.
 */
export function RecoveryCodes(props: {
  codes: string[];
  confirmLabel: string;
  checkboxLabel?: string;
  onConfirm: () => void;
  busy?: boolean;
  size?: ControlSize;
}) {
  const saved = signal(false);
  const text = () => props.codes.join("\n");
  // web/'s two-column grid fills row by row.
  const rows = () => {
    const pairs: string[][] = [];
    for (let i = 0; i < props.codes.length; i += 2) pairs.push(props.codes.slice(i, i + 2));
    return pairs;
  };
  const download = () =>
    downloadText(`Lumilio Photos recovery codes\nGenerated ${new Date().toLocaleString()}\n\n${text()}\n`, "lumilio-recovery-codes.txt")
      // Without a download (native, or the host refused) the codes stay on screen; Copy all still works.
      .catch(() => undefined);
  return (
    <View class="gap-4">
      <Alert tone="warning">{t("auth.bootstrap.recovery.warning")}</Alert>
      <View testID="recovery-codes" selectable class="gap-2 rounded-lg border border-border bg-bg-sunken p-4">
        <Each of={rows()} key={(pair) => pair.join(" ")}>
          {(pair) => (
            <View class="flex-row gap-4">
              <Each of={pair()} key={(code) => code}>
                {(code) => <Text class="min-w-0 flex-1 font-mono text-xs tabular-nums text-fg">{code()}</Text>}
              </Each>
              <If when={pair().length < 2}>
                <View class="flex-1" />
              </If>
            </View>
          )}
        </Each>
      </View>
      <View class="flex-row gap-2">
        <View class="flex-1">
          <Button variant="secondary" fullWidth leadingIcon="lucide/download" label={t("auth.bootstrap.recovery.download")} onPress={() => void download()} />
        </View>
        <View class="flex-1">
          <CopyButton text={text()} label={t("auth.bootstrap.recovery.copyAll")} fullWidth />
        </View>
      </View>
      <Checkbox label={props.checkboxLabel ?? t("auth.bootstrap.recovery.savedConfirm")} checked={saved()} onChange={(value) => saved.set(value)} />
      <Button variant="primary" size={props.size ?? "md"} fullWidth pending={props.busy} disabled={!saved()} label={props.confirmLabel} onPress={props.onConfirm} />
    </View>
  );
}

/** The authenticator QR code: dark on white in both themes so scanners read it. */
export function AuthQr(props: { value: string; size?: number }) {
  const size = () => props.size ?? 168;
  return (
    <If when={props.value}>
      {/* A named image (nsh's Image takes no image role; as RouteStrip). */}
      <View role="image" accessibilityLabel={t("auth.mfa.qrAlt")} class="overflow-hidden rounded-md border border-border" style={{ width: size(), height: size() }}>
        <Image src={qrSource(props.value)} style={{ width: "100%", height: "100%" }} />
      </View>
    </If>
  );
}

type Secondary = { label: string; onPress: () => void; disabled?: boolean };

/** The action row of a setup step: a quiet way out on the left, the ink action on the right (full width alone). */
function SetupActions(props: { secondary?: Secondary; size: ControlSize; label: string; leadingIcon?: "lucide/fingerprint-pattern"; busy?: boolean; disabled: boolean; onPress: () => void }) {
  return (
    <View class="flex-row items-center gap-2">
      <If when={props.secondary}>
        {(secondary) => <Button variant="ghost" size={props.size} label={secondary().label} disabled={secondary().disabled} onPress={secondary().onPress} />}
      </If>
      <View class={props.secondary ? "ml-auto" : "flex-1"}>
        <Button
          variant="primary"
          size={props.size}
          fullWidth={!props.secondary}
          leadingIcon={props.leadingIcon}
          pending={props.busy}
          disabled={props.disabled}
          label={props.label}
          onPress={props.onPress}
        />
      </View>
    </View>
  );
}

/** Scan the QR code (or type the key), then confirm with one code. */
export function TotpSetup(props: {
  otpauthUri: string;
  secret: string;
  code: string;
  onCodeChange: (value: string) => void;
  onVerify: () => void;
  busy?: boolean;
  /** The failure in words, shown on the code field. */
  error?: string;
  verifyLabel?: string;
  /** First-run screens use 40 px controls and a quiet way out. */
  size?: ControlSize;
  secondary?: Secondary;
}) {
  const reveal = signal(false);
  const size = () => props.size ?? "md";
  const verify = () => {
    if (props.code.length >= 6 && !props.busy) props.onVerify();
  };
  return (
    <View class="gap-4">
      <Text class="text-sm text-fg-muted">{t("auth.bootstrap.totp.setup.openAppSub")}</Text>
      <View class="items-start gap-2">
        <AuthQr value={props.otpauthUri} />
        <Button
          variant="link"
          size="sm"
          label={reveal() ? t("auth.bootstrap.totp.setup.hideKey") : t("auth.bootstrap.totp.setup.showKey")}
          onPress={() => reveal.set(!reveal())}
        />
        <If when={reveal()}>
          <View class="flex-row items-center gap-1">
            <View selectable>
              <Text class="font-mono text-xs text-fg">{props.secret}</Text>
            </View>
            <CopyButton text={props.secret.replace(/ /g, "")} />
          </View>
        </If>
      </View>
      <OneTimeCodeInput
        label={t("auth.bootstrap.totp.setup.enterCode")}
        size={size()}
        value={props.code}
        error={props.error}
        onValueChange={props.onCodeChange}
        onSubmit={verify}
      />
      <SetupActions
        secondary={props.secondary}
        size={size()}
        busy={props.busy}
        disabled={props.code.length < 6}
        label={props.verifyLabel ?? t("auth.bootstrap.totp.setup.verifyButton")}
        onPress={verify}
      />
    </View>
  );
}

/** A passkey needs a fresh authenticator code first; then one button starts the ceremony. */
export function PasskeySetup(props: {
  code: string;
  onCodeChange: (value: string) => void;
  onCreate: () => void;
  busy?: boolean;
  error?: string;
  actionLabel: string;
  size?: ControlSize;
  secondary?: Secondary;
}) {
  const size = () => props.size ?? "md";
  const create = () => {
    if (props.code.length >= 6 && !props.busy) props.onCreate();
  };
  return (
    <View class="gap-4">
      <Text class="text-sm text-fg-muted">{t("auth.register.passkeyDescription")}</Text>
      <OneTimeCodeInput
        label={t("auth.register.passkeySecurityCode")}
        hint={t("auth.register.passkeySecurityCodeHint")}
        required
        size={size()}
        value={props.code}
        error={props.error}
        onValueChange={props.onCodeChange}
        onSubmit={create}
      />
      <SetupActions
        secondary={props.secondary}
        size={size()}
        leadingIcon="lucide/fingerprint-pattern"
        busy={props.busy}
        disabled={props.code.length < 6}
        label={props.actionLabel}
        onPress={create}
      />
    </View>
  );
}
