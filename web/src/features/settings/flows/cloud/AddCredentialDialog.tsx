import { useEffect, useMemo, useState, type FormEvent } from "react";
import { Alert, Button, Dialog, Field, Input } from "@lumilio/ui";
import { Group, Row } from "@/components/ledger";
import { localizeProblem } from "@/lib/http-commons/problem";
import { useI18n } from "@/lib/i18n.tsx";
import {
  createProviderTextResolver,
  useCloudProviders,
  useCreateCloudCredential,
  useVerifyCloudCredentialChallenge,
  type CloudAuthChallenge,
  type CloudCredential,
  type CloudProvider,
} from "@/features/cloud";
import {
  areRequiredCloudFieldsFilled,
  createCloudCredentialFormValues,
  type CloudCredentialFormValues,
} from "../../model/cloudCredentialForm";
import { CredentialFields } from "./CredentialFields";

export interface ResumeChallenge {
  credential: CloudCredential;
  challenge: CloudAuthChallenge;
}

interface AddCredentialDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  /** Opens straight on a verification challenge that a reconnect asked for. */
  resume: ResumeChallenge | null;
  /** Called with the finished-action sentence once the credential is connected or verified. */
  onDone: (message: string) => void;
}

/** Choose a provider, enter its credentials, and answer its verification challenge. */
export function AddCredentialDialog({
  open,
  onOpenChange,
  resume,
  onDone,
}: AddCredentialDialogProps) {
  const { t } = useI18n();
  const providerText = createProviderTextResolver(t);
  const providersQuery = useCloudProviders();
  const createCredential = useCreateCloudCredential();
  const verifyChallenge = useVerifyCloudCredentialChallenge();

  const [providerChoice, setProviderChoice] = useState<string | null>(null);
  const [displayName, setDisplayName] = useState("");
  const [formValues, setFormValues] = useState<CloudCredentialFormValues>({});
  const [pendingCredential, setPendingCredential] = useState<CloudCredential | null>(null);
  const [pendingChallenge, setPendingChallenge] = useState<CloudAuthChallenge | null>(null);
  const [challengeValues, setChallengeValues] = useState<CloudCredentialFormValues>({});
  const [error, setError] = useState<string | null>(null);

  const providers = useMemo(() => providersQuery.data?.providers ?? [], [providersQuery.data]);
  const selectedProvider = providers.find((provider) => provider.id === providerChoice) ?? null;
  const pending = createCredential.isPending || verifyChallenge.isPending;

  useEffect(() => {
    if (!open) return;
    setError(null);
    setDisplayName("");
    setFormValues({});
    setProviderChoice(null);
    setPendingCredential(resume?.credential ?? null);
    setPendingChallenge(resume?.challenge ?? null);
    setChallengeValues(createCloudCredentialFormValues(resume?.challenge.fields));
  }, [open, resume]);

  const chooseProvider = (provider: CloudProvider) => {
    if (!provider.id) return;
    setProviderChoice(provider.id);
    setFormValues(createCloudCredentialFormValues(provider.form_fields));
  };

  const handleCreate = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (!selectedProvider?.id) return;
    setError(null);
    try {
      const result = await createCredential.mutateAsync({
        body: {
          display_name: displayName.trim() || undefined,
          provider: selectedProvider.id,
          inputs: formValues,
        },
      });
      const credential = result.credential;
      if (!credential) {
        throw new Error(
          t("settings.cloud.errors.emptyCredentialResponse", "Credential response was empty."),
        );
      }
      if (result.auth_status === "challenge_required" && result.challenge) {
        setPendingCredential(credential);
        setPendingChallenge(result.challenge);
        setChallengeValues(createCloudCredentialFormValues(result.challenge.fields));
      } else {
        onOpenChange(false);
        onDone(t("settings.cloud.messages.connected", "Cloud credential connected."));
      }
    } catch (cause) {
      setError(
        localizeProblem(
          cause,
          t,
          t("settings.cloud.errors.createFailed", "Failed to create cloud credential."),
        ),
      );
    }
  };

  const handleVerify = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (!pendingCredential?.id) return;
    setError(null);
    try {
      await verifyChallenge.mutateAsync({
        params: { path: { id: pendingCredential.id } },
        body: { inputs: challengeValues },
      });
      onOpenChange(false);
      onDone(t("settings.cloud.messages.verified", "Cloud credential verified."));
    } catch (cause) {
      setError(
        localizeProblem(
          cause,
          t,
          t("settings.cloud.errors.verifyFailed", "Failed to verify credential challenge."),
        ),
      );
    }
  };

  const failure = error ? <Alert tone="danger">{error}</Alert> : undefined;

  if (pendingChallenge) {
    return (
      <Dialog
        open={open}
        onOpenChange={onOpenChange}
        dismissible={!pending}
        title={
          providerText(pendingChallenge.title) ||
          t("settings.cloud.verifyTitle", "Verification required")
        }
        description={
          providerText(pendingChallenge.description, pendingChallenge.params) ||
          t("settings.cloud.verifyDescription", {
            defaultValue: "Complete verification for {{name}}.",
            name: pendingCredential?.display_name,
          })
        }
        error={failure}
        primaryAction={{
          label: t("settings.cloud.verify", "Verify"),
          form: "cloud-challenge-form",
          pending: verifyChallenge.isPending,
          disabled: !areRequiredCloudFieldsFilled(pendingChallenge.fields, challengeValues),
        }}
      >
        <form
          id="cloud-challenge-form"
          className="flex flex-col gap-4"
          onSubmit={(event) => void handleVerify(event)}
        >
          <CredentialFields
            fields={pendingChallenge.fields ?? []}
            values={challengeValues}
            onChange={(name, value) =>
              setChallengeValues((current) => ({ ...current, [name]: value }))
            }
            disabled={verifyChallenge.isPending}
            providerText={providerText}
          />
        </form>
      </Dialog>
    );
  }

  if (selectedProvider) {
    return (
      <Dialog
        open={open}
        onOpenChange={onOpenChange}
        dismissible={!pending}
        title={t("settings.cloud.providerFormTitle", {
          defaultValue: "Add {{provider}} credential",
          provider: providerText(selectedProvider.title),
        })}
        description={
          providerText(selectedProvider.security_note) ||
          t(
            "settings.cloud.providerFormDescription",
            "Enter the provider-specific credentials to connect this account.",
          )
        }
        error={failure}
        secondaryAction={{
          label: t("common.back", "Back"),
          onClick: () => setProviderChoice(null),
          disabled: pending,
        }}
        primaryAction={{
          label: t("settings.cloud.connectCredential", "Connect credential"),
          form: "cloud-credential-form",
          pending: createCredential.isPending,
          disabled: !areRequiredCloudFieldsFilled(selectedProvider.form_fields, formValues),
        }}
      >
        <form
          id="cloud-credential-form"
          className="flex flex-col gap-4"
          onSubmit={(event) => void handleCreate(event)}
        >
          <Field label={t("settings.cloud.fields.label", "Label")} disabled={pending}>
            <Input
              value={displayName}
              placeholder={t("settings.cloud.placeholders.label", "Personal cloud account")}
              onChange={(event) => setDisplayName(event.target.value)}
            />
          </Field>
          <CredentialFields
            fields={selectedProvider.form_fields ?? []}
            values={formValues}
            onChange={(name, value) => setFormValues((current) => ({ ...current, [name]: value }))}
            disabled={createCredential.isPending}
            providerText={providerText}
          />
        </form>
      </Dialog>
    );
  }

  return (
    <Dialog
      open={open}
      onOpenChange={onOpenChange}
      title={t("settings.cloud.providerTitle", "Choose provider")}
      description={t(
        "settings.cloud.providerDescription",
        "Choose the cloud provider to connect. More providers can be added here later.",
      )}
    >
      {providersQuery.isError ? (
        <Alert
          tone="warning"
          action={
            <Button size="sm" onClick={() => void providersQuery.refetch()}>
              {t("common.retry", "Retry")}
            </Button>
          }
        >
          {t("settings.cloud.providersError", "Cloud providers could not be loaded.")}
        </Alert>
      ) : (
        <Group>
          {providers.map((provider) => (
            <Row
              key={provider.id}
              icon="cloud-import"
              name={providerText(provider.title)}
              description={providerText(provider.description)}
              action={
                <Button
                  size="sm"
                  disabled={provider.status !== "enabled"}
                  onClick={() => chooseProvider(provider)}
                >
                  {t("common.select", "Select")}
                </Button>
              }
            />
          ))}
        </Group>
      )}
    </Dialog>
  );
}
