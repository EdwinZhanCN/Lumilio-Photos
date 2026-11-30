import React from "react";
import { Navigate, useLocation } from "react-router-dom";
import { useI18n } from "@/lib/i18n.tsx";
import { EntryNotice } from "../../components/EntryShell.tsx";
import { useAuth } from "../../state/useAuth";

interface ProtectedRouteProps {
  children: React.ReactNode;
}

const ProtectedRoute: React.FC<ProtectedRouteProps> = ({ children }) => {
  const { isAuthenticated, isLoading } = useAuth();
  const { t } = useI18n();
  const location = useLocation();

  if (isLoading) {
    return (
      <EntryNotice>
        {t("auth.protectedRoute.loading", { defaultValue: "Checking your session." })}
      </EntryNotice>
    );
  }

  if (!isAuthenticated) {
    // Redirect to login but save the current location to return to after login
    return <Navigate to="/login" state={{ from: location }} replace />;
  }

  return <>{children}</>;
};

export default ProtectedRoute;
