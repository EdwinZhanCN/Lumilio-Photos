import { Trash2 } from "lucide-react";
import { useMemo, useState } from "react";
import { Alert, Button, Dialog, Field, Input, PasswordInput, SegmentedControl } from "@lumilio/ui";
import { Group, Row, Timestamp } from "@/components/ledger";
import { $api } from "@/lib/http-commons/queryClient";
import { localizeProblem } from "@/lib/http-commons/problem";
import { useI18n } from "@/lib/i18n.tsx";
import {
  createPasskeyCredential,
  getPasskeySupport,
  getPasskeySupportMessage,
  useAuth,
  useBeginPasskeyEnrollment,
  useDeletePasskey,
  useMFAStatus,
  usePasskeys,
  useVerifyPasskeyEnrollment,
} from "@/features/auth";

interface PasskeysDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
}

type Feedback = { tone: "success" | "danger"; message: string } | null;
type SecurityMethod = "totp" | "recovery_code";

/** Passkeys registered to this account; changing them needs the password and a current code. */
export function PasskeysDialog({ open, onOpenChange }: PasskeysDialogProps) {
  const { t } = useI18n();
  const { completeAuth } = useAuth();
  const mfaStatus = useMFAStatus().data;
  const passkeysQuery = usePasskeys();
  const beginEnrollment = useBeginPasskeyEnrollment();
  const verifyEnrollment = useVerifyPasskeyEnrollment();
  const deletePasskey = useDeletePasskey();
  const securityVerify = $api.useMutation("post", "/api/v1/auth/security/verify");
  const support = useMemo(() => getPasskeySupport(), []);

  const [password, setPassword] = useState("");
  const [code, setCode] = useState("");
  const [method, setMethod] = useState<SecurityMethod>("totp");
  const [feedback, setFeedback] = useState<Feedback>(null);

  const totpEnabled = mfaStatus?.totp_enabled ?? false;
  const passkeys = passkeysQuery.passkeys;
  const busy =
    beginEnrollment.isPending ||
    verifyEnrollment.isPending ||
    deletePasskey.isPending ||
    securityVerify.isPending;

  const clearSecurity = () => {
    setPassword("");
    setCode("");
    setMethod("totp");
  };

  const verifySecurity = async () => {
    const security = await securityVerify.mutateAsync({
      body: {
        current_password: password,
        code,
        method,
        purpose: "passkey_mutation",
      },
    });
    if (!security?.security_token) throw new Error("Security verification failed.");
    return security.security_token;
  };

  const handleAdd = async () => {
    setFeedback(null);
    try {
      const securityToken = await verifySecurity();
      const optionsResponse = await beginEnrollment.mutateAsync({});
      if (!optionsResponse.challenge_token) {
        throw new Error("Failed to start passkey enrollment.");
      }
      const credential = await createPasskeyCredential(optionsResponse.options);
      const response = await verifyEnrollment.mutateAsync({
        body: {
          challenge_token: optionsResponse.challenge_token,
          credential,
          security_token: securityToken,
        },
      });
      if (!response.session) throw new Error("Session replacement was not returned.");
      await completeAuth(response.session);
      clearSecurity();
      setFeedback({
        tone: "success",
        message: t("settings.account.passkeys.added", "Passkey added successfully."),
      });
    } catch (error) {
      setFeedback({
        tone: "danger",
        message: localizeProblem(
          error,
          t,
          t("settings.account.passkeys.addFailed", "Failed to add passkey."),
        ),
      });
    }
  };

  const handleDelete = async (passkeyID: number) => {
    setFeedback(null);
    if (!Number.isFinite(passkeyID) || passkeyID <= 0) {
      setFeedback({
        tone: "danger",
        message: t("settings.account.passkeys.invalidID", "Invalid passkey ID."),
      });
      return;
    }
    try {
      const securityToken = await verifySecurity();
      const response = await deletePasskey.mutateAsync({
        params: { path: { id: passkeyID } },
        body: { security_token: securityToken },
      });
      if (!response.session) throw new Error("Session replacement was not returned.");
      await completeAuth(response.session);
      clearSecurity();
      setFeedback({
        tone: "success",
        message: t("settings.account.passkeys.removed", "Passkey removed successfully."),
      });
    } catch (error) {
      setFeedback({
        tone: "danger",
        message: localizeProblem(
          error,
          t,
          t("settings.account.passkeys.removeFailed", "Failed to remove passkey."),
        ),
      });
    }
  };

  const credentialsReady = Boolean(password) && Boolean(code);
  const unavailableReason = !support.supported
    ? getPasskeySupportMessage(t, support.reasonKey)
    : !totpEnabled
      ? t(
          "settings.account.mfa.passkeyRequiresTotp",
          "Enable an authenticator app (TOTP) first. A passkey can only be added on top of it.",
        )
      : null;

  return (
    <Dialog
      open={open}
      onOpenChange={onOpenChange}
      size="md"
      title={t("settings.account.mfa.enrolledPasskeys", "Passkeys")}
      description={t(
        "settings.account.mfa.enrolledPasskeysHint",
        "Manage the passkey credentials registered to this account.",
      )}
      dismissible={!busy}
      cancelLabel={t("common.close", "Close")}
      error={
        feedback?.tone === "danger" ? <Alert tone="danger">{feedback.message}</Alert> : undefined
      }
      primaryAction={{
        label: t("settings.account.mfa.addPasskey", "Add Passkey"),
        pending: beginEnrollment.isPending || verifyEnrollment.isPending,
        disabled: Boolean(unavailableReason) || busy || !credentialsReady,
        onClick: () => void handleAdd(),
      }}
    >
      <div className="flex flex-col gap-4">
        {feedback?.tone === "success" ? <Alert tone="success">{feedback.message}</Alert> : null}

        <div className="flex flex-col gap-3">
          <div className="flex flex-col gap-0.5">
            <h3 className="text-body font-medium">
              {t("settings.account.mfa.passkeySecurityTitle", "Confirm account security")}
            </h3>
            <p className="text-caption text-fg-muted">
              {t(
                "settings.account.mfa.passkeySecurityHint",
                "Enter your password and a current authenticator code before changing passkeys.",
              )}
            </p>
          </div>
          <Field label={t("auth.login.password", "Password")}>
            <PasswordInput
              autoComplete="current-password"
              value={password}
              onChange={(event) => setPassword(event.target.value)}
            />
          </Field>
          <SegmentedControl
            size="sm"
            aria-label={t("settings.account.mfa.methodLabel", "Verification method")}
            value={method}
            onValueChange={(next) => setMethod(next === "recovery_code" ? "recovery_code" : "totp")}
            options={[
              { value: "totp", label: t("auth.mfa.totpCode", "Authenticator code") },
              { value: "recovery_code", label: t("auth.mfa.recoveryCode", "Recovery code") },
            ]}
          />
          <Field
            label={
              method === "totp"
                ? t("auth.mfa.totpCode", "Authenticator code")
                : t("auth.mfa.recoveryCode", "Recovery code")
            }
          >
            <Input
              inputMode={method === "totp" ? "numeric" : undefined}
              autoComplete="one-time-code"
              value={code}
              onChange={(event) => setCode(event.target.value)}
            />
          </Field>
        </div>

        {unavailableReason ? (
          <p className="text-caption text-fg-muted">{unavailableReason}</p>
        ) : null}

        {passkeysQuery.isLoading ? (
          <p className="text-body text-fg-muted">{t("common.loading", "Loading...")}</p>
        ) : passkeysQuery.isError ? (
          <Alert
            tone="warning"
            action={
              <Button size="sm" onClick={() => void passkeysQuery.refetch()}>
                {t("common.retry", "Retry")}
              </Button>
            }
          >
            {t("settings.account.mfa.passkeyLoadError", "Passkeys are temporarily unavailable.")}
          </Alert>
        ) : passkeys.length === 0 ? (
          <p className="text-body text-fg-muted">
            {t("settings.account.mfa.noPasskeys", "No passkeys enrolled yet")}
          </p>
        ) : (
          <Group aria-label={t("settings.account.mfa.enrolledPasskeys", "Passkeys")}>
            {passkeys.map((passkey) => (
              <Row
                key={passkey.passkey_id}
                name={passkey.label}
                description={
                  <>
                    {t("settings.account.mfa.passkeyCreated", "Created")}{" "}
                    <Timestamp value={passkey.created_at ?? null} />
                  </>
                }
                state={
                  passkey.last_used_at ? (
                    <span className="text-caption text-fg-muted">
                      {t("settings.account.mfa.passkeyLastUsed", "Last used")}{" "}
                      <Timestamp value={passkey.last_used_at} />
                    </span>
                  ) : undefined
                }
                action={
                  <Button
                    size="sm"
                    variant="ghost"
                    leadingIcon={<Trash2 />}
                    disabled={busy || !passkey.passkey_id || !credentialsReady}
                    onClick={() => void handleDelete(passkey.passkey_id ?? 0)}
                  >
                    {t("common.remove", "Remove")}
                  </Button>
                }
              />
            ))}
          </Group>
        )}
      </div>
    </Dialog>
  );
}
