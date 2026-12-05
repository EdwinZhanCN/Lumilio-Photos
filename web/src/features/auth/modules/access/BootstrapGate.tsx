import React from "react";
import { Navigate, useLocation } from "react-router-dom";
import { Button } from "@lumilio/ui";
import { EntryNotice } from "../../components/EntryShell.tsx";
import { useI18n } from "@/lib/i18n.tsx";
import { useSetupStatus } from "../../api/useSetupStatus.ts";
import { useAuth } from "../../state/useAuth.ts";

const BOOTSTRAP_PATH = "/bootstrap";

const isBootstrapPath = (pathname: string) =>
  pathname === BOOTSTRAP_PATH || pathname.startsWith(`${BOOTSTRAP_PATH}/`);

const BootstrapGate: React.FC<{ children: React.ReactNode }> = ({ children }) => {
  const { t } = useI18n();
  const location = useLocation();
  const bootstrapQuery = useSetupStatus();
  const { isAuthenticated } = useAuth();
  // Bootstrap mode = no admin account exists yet (the next registration becomes
  // the admin). Folds the former /auth/bootstrap-status into /setup/status.
  const isBootstrapMode = !(bootstrapQuery.data?.admin_initialized ?? true);
  const isBootstrapRoute = isBootstrapPath(location.pathname);

  if (bootstrapQuery.isLoading) {
    return (
      <EntryNotice>
        {t("auth.bootstrap.gate.loading", { defaultValue: "Preparing setup..." })}
      </EntryNotice>
    );
  }

  if (bootstrapQuery.isError) {
    return (
      <EntryNotice
        action={
          <Button variant="outline" onClick={() => void bootstrapQuery.refetch()}>
            {t("common.retry", { defaultValue: "Retry" })}
          </Button>
        }
      >
        {t("auth.bootstrap.gate.statusError", {
          defaultValue: "Unable to verify bootstrap status.",
        })}
      </EntryNotice>
    );
  }

  if (isBootstrapMode && !isBootstrapRoute) {
    return <Navigate to={BOOTSTRAP_PATH} replace />;
  }

  // Once the first admin is created, bootstrap mode flips to false — but the
  // freshly-registered user is still authenticated and stepping through the
  // optional MFA onboarding on /bootstrap. Keep them here until they finish;
  // only bounce unauthenticated visitors who land on /bootstrap after setup.
  if (!isBootstrapMode && isBootstrapRoute && !isAuthenticated) {
    return <Navigate to="/login" replace />;
  }

  return <>{children}</>;
};

export default BootstrapGate;
