import type { PropsWithChildren } from "react";
import { ErrorBoundary, type FallbackProps } from "react-error-boundary";
import { Button } from "@lumilio/ui";
import { useI18n } from "@/lib/i18n.tsx";

export function RootErrorFallback({ resetErrorBoundary }: FallbackProps): React.ReactNode {
  const { t } = useI18n();

  return (
    <main
      className="mx-auto w-full max-w-3xl px-6 py-16 text-fg"
      aria-labelledby="root-error-title"
    >
      <div className="flex max-w-md flex-col items-start gap-2">
        <h1 id="root-error-title" className="text-title">
          {t("rootError.title", "Lumilio Photos could not continue")}
        </h1>
        <p className="text-body text-fg-muted">
          {t(
            "rootError.description",
            "Reload the application to recover. Your original photos and Repositories are not changed.",
          )}
        </p>
        <div className="pt-2">
          <Button variant="outline" onClick={resetErrorBoundary}>
            {t("rootError.reload", "Reload application")}
          </Button>
        </div>
      </div>
    </main>
  );
}

export default function RootErrorBoundary({ children }: PropsWithChildren): React.ReactNode {
  return (
    <ErrorBoundary
      FallbackComponent={RootErrorFallback}
      onReset={() => window.location.reload()}
      onError={(error, info) => console.error("[app] unhandled render error", error, info)}
    >
      {children}
    </ErrorBoundary>
  );
}
