import { useMemo, type ReactNode } from "react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import GlobalProvider from "@/contexts/GlobalContext";
import "@/styles/App.css";
import "katex/dist/katex.min.css";
import "streamdown/styles.css";
import { Notifications } from "@/features/notifications";
import { PreferencesEffects } from "@/features/settings";
import { AuthProvider } from "@/features/auth";
import { resetLumilioSession } from "@/features/lumilio";
import AppRouter from "@/app/router/AppRouter";
import HealthPoller from "@/app/status/HealthPoller";
import { TooltipProvider, UiStringsProvider, type UiStrings } from "@lumilio/ui";
import { useI18n } from "@/lib/i18n.tsx";

const queryClient = new QueryClient();

/** The primitives' default accessible names, from the translation bundle. */
function useAppUiStrings(): UiStrings {
  const { t, i18n } = useI18n();
  const language = i18n.resolvedLanguage ?? i18n.language;
  return useMemo(
    () => ({
      close: t("ui.close", "Close"),
      cancel: t("ui.cancel", "Cancel"),
      confirm: t("ui.confirm", "Confirm"),
      loading: t("ui.loading", "Loading"),
      clear: t("ui.clear", "Clear"),
      more: t("ui.more", "More"),
      edit: t("ui.edit", "Edit"),
      save: t("ui.save", "Save"),
      required: t("ui.required", "Required"),
      noResults: t("ui.noResults", "No results"),
      showPassword: t("ui.showPassword", "Show password"),
      hidePassword: t("ui.hidePassword", "Hide password"),
      previous: t("ui.previous", "Previous"),
      next: t("ui.next", "Next"),
      stepOf: (current: number, total: number) =>
        t("ui.stepOf", {
          current,
          total,
          defaultValue: "Step {{current}} of {{total}}",
        }),
    }),
    // `t` changes with the language.
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [t, language],
  );
}

function App(): ReactNode {
  const uiStrings = useAppUiStrings();
  return (
    <UiStringsProvider strings={uiStrings}>
      <TooltipProvider>
        <PreferencesEffects>
          <GlobalProvider>
            <QueryClientProvider client={queryClient}>
              <AuthProvider resetFeatureState={resetLumilioSession}>
                <AppRouter />
              </AuthProvider>
              <HealthPoller />
            </QueryClientProvider>
            <Notifications />
          </GlobalProvider>
        </PreferencesEffects>
      </TooltipProvider>
    </UiStringsProvider>
  );
}

export default App;
