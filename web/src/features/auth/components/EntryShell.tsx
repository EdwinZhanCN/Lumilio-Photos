import type { ReactNode } from "react";
import { cx } from "@lumilio/ui";
import { useI18n } from "@/lib/i18n.tsx";

type EntryShellProps = {
  title: ReactNode;
  description?: ReactNode;
  /** First-run only: the count is a caption above the title and the title is `display`. */
  step?: { current: number; total: number };
  /** First-run screens carry more content than a sign-in form. */
  wide?: boolean;
  children: ReactNode;
};

/**
 * The one layout of every entry page: a centred column on `bg-bg` with the
 * colour-fan mark, the title, and the page's content. No card, no shadow.
 */
export function EntryShell({ title, description, step, wide = false, children }: EntryShellProps) {
  const { t } = useI18n();
  const appName = t("app.name", { defaultValue: "Lumilio Photos" });
  return (
    <main className="flex min-h-dvh justify-center bg-bg px-4 py-12 text-fg sm:items-center">
      <div className={cx("flex w-full flex-col gap-6", wide ? "max-w-120" : "max-w-90")}>
        <img
          src="/logo.png"
          alt={t("auth.common.logoAlt", { appName })}
          className="size-10 object-contain"
        />
        <header className="flex flex-col gap-1">
          {step ? (
            <p className="text-caption text-fg-subtle">
              {t("auth.bootstrap.stepCount", {
                defaultValue: "Step {{current}} of {{total}}",
                current: step.current,
                total: step.total,
              })}
            </p>
          ) : null}
          <h1 className={step ? "text-display text-fg" : "text-page text-fg"}>{title}</h1>
          {description ? <p className="text-body text-fg-muted">{description}</p> : null}
        </header>
        {children}
      </div>
    </main>
  );
}

/** One sentence and, at most, one action: the fallback of every access gate. */
export function EntryNotice({ children, action }: { children: ReactNode; action?: ReactNode }) {
  return (
    <main className="flex min-h-dvh items-center justify-center bg-bg px-4 text-fg">
      <div className="flex w-full max-w-90 flex-col items-start gap-3">
        <p className="text-body text-fg-muted">{children}</p>
        {action}
      </div>
    </main>
  );
}
