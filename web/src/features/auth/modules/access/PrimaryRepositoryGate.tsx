import React from "react";
import { RefreshCw } from "lucide-react";
import { Alert, Button } from "@lumilio/ui";
import { useI18n } from "@/lib/i18n.tsx";
import { useSetupStatus } from "../../api/useSetupStatus.ts";
import { EntryNotice, EntryShell } from "../../components/EntryShell.tsx";
import PrimarySetupPanel from "../../flows/primary-setup/PrimarySetupPanel.tsx";

/**
 * Keeps the app behind the Primary Repository until setup created or adopted
 * one. A degraded, established instance stays usable with a recovery banner:
 * setup completion is durable and never reopened by a runtime storage fault.
 */
const PrimaryRepositoryGate: React.FC<{ children: React.ReactNode }> = ({ children }) => {
  const { t } = useI18n();
  const setupQuery = useSetupStatus();
  const primaryReady = setupQuery.data?.primary_repository_initialized ?? false;

  if (setupQuery.isLoading) {
    return (
      <EntryNotice>
        {t("auth.primaryRepository.loading", {
          defaultValue: "Checking Primary Repository setup...",
        })}
      </EntryNotice>
    );
  }

  if (primaryReady) {
    if (setupQuery.data?.runtime_state === "degraded") {
      return (
        <>
          <Alert
            tone="warning"
            className="m-4"
            title={t("auth.storageRecovery.title", "Storage recovery is required")}
            action={
              <Button
                size="sm"
                leadingIcon={<RefreshCw />}
                pending={setupQuery.isFetching}
                onClick={() => void setupQuery.refetch()}
              >
                {t("auth.storageRecovery.checkAgain", "Check Again")}
              </Button>
            }
          >
            {t(
              "auth.storageRecovery.description",
              "Restore the Default Storage Location and Primary Repository unchanged. Other Repositories work.",
            )}
          </Alert>
          {children}
        </>
      );
    }
    return <>{children}</>;
  }

  return (
    <EntryShell
      wide
      title={t("auth.primarySetup.title", "Set up the Primary Repository")}
      description={t("auth.primaryRepository.description", {
        defaultValue:
          "The Repository in the Default Storage Location's primary/ folder, used when no other is selected.",
      })}
    >
      {setupQuery.isError ? (
        <Alert tone="danger">
          {t("auth.primaryRepository.statusError", {
            defaultValue: "Unable to load Primary Repository defaults.",
          })}
        </Alert>
      ) : null}
      <PrimarySetupPanel variant="gate" onCompleted={() => void setupQuery.refetch()} />
    </EntryShell>
  );
};

export default PrimaryRepositoryGate;
