import { useEffect, useState, type CSSProperties } from "react";
import { Toaster as Sonner, type ToasterProps } from "sonner";
import { CircleCheckIcon, InfoIcon, OctagonXIcon, TriangleAlertIcon } from "lucide-react";
import { Spinner } from "@lumilio/ui";
import { getSystemThemeMode } from "@/lib/theme/themePreferences";

function resolveTheme(): ToasterProps["theme"] {
  if (typeof document === "undefined") return "light";

  const dataTheme = document.documentElement.dataset.theme;
  if (dataTheme === "dark" || dataTheme === "light") return dataTheme;

  return getSystemThemeMode();
}

/**
 * Sonner drawn with the project tokens: a raised surface with a hairline,
 * `lg` radius and the overlay shadow, state shown by the colour of its icon
 * only. Five seconds by default, on the toast layer above dialogs.
 */
const Toaster = ({ ...props }: ToasterProps) => {
  const [theme, setTheme] = useState<ToasterProps["theme"]>(resolveTheme);

  useEffect(() => {
    const updateTheme = () => setTheme(resolveTheme());

    updateTheme();

    const observer = new MutationObserver(updateTheme);
    observer.observe(document.documentElement, {
      attributes: true,
      attributeFilter: ["data-theme"],
    });

    const media = window.matchMedia("(prefers-color-scheme: dark)");
    media.addEventListener("change", updateTheme);

    return () => {
      observer.disconnect();
      media.removeEventListener("change", updateTheme);
    };
  }, []);

  return (
    <Sonner
      theme={theme}
      className="toaster group"
      closeButton={false}
      icons={{
        success: <CircleCheckIcon className="size-4" />,
        info: <InfoIcon className="size-4" />,
        warning: <TriangleAlertIcon className="size-4" />,
        error: <OctagonXIcon className="size-4" />,
        loading: <Spinner size={16} label={null} />,
      }}
      style={{ zIndex: "var(--z-index-toast)" } as CSSProperties}
      toastOptions={{
        duration: 5000,
        unstyled: true,
        classNames: {
          toast:
            "flex w-(--width) items-center gap-3 rounded-lg border border-border bg-bg-raised p-3 text-body text-fg shadow-overlay",
          icon: "shrink-0 text-fg-muted",
          content: "min-w-0 flex-1",
          title: "text-body font-medium",
          description: "text-caption text-fg-muted",
          success: "[&_[data-icon]]:text-success",
          warning: "[&_[data-icon]]:text-warning",
          error: "[&_[data-icon]]:text-danger",
          actionButton:
            "ml-auto inline-flex h-7 shrink-0 cursor-pointer items-center rounded-md border border-border-strong px-2 text-body font-medium text-fg transition-colors duration-fast hover:bg-hover",
          cancelButton:
            "inline-flex h-7 shrink-0 cursor-pointer items-center rounded-md px-2 text-body text-fg-muted transition-colors duration-fast hover:bg-hover hover:text-fg",
        },
      }}
      {...props}
    />
  );
};

export { Toaster };
