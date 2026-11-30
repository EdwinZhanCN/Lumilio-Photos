import { MenuLabel, MenuRadioGroup, MenuRadioItem } from "@lumilio/ui";
import { useI18n } from "@/lib/i18n.tsx";
import { listWidgets } from "../registry";

/** Localized name for a view. Static t() calls (not t(def.label)) so the i18n
 * extractor can see them; unknown views fall back to their type id. */
function useViewName() {
  const { t } = useI18n();
  return (type: string): string => {
    switch (type) {
      case "cover_card":
        return t("lumilio.widgets.view.cover", "Cover");
      case "number_card":
        return t("lumilio.widgets.view.number", "Stat");
      case "spark_card":
        return t("lumilio.widgets.view.spark", "Timeline");
      case "mosaic_card":
        return t("lumilio.widgets.view.mosaic", "Mosaic");
      default:
        return type;
    }
  };
}

interface ViewSwitcherProps {
  /** Currently rendered view (widget type). */
  current: string;
  /** Switch to another view. */
  onChange: (view: string) => void;
}

/** The "View" section of a card's menu. A widget is a window onto one set of
 * assets; every registered view consumes the same data, so switching is purely
 * a change of presentation. Used by pins (saved) and inline results (local
 * until pinned). Render inside a `Menu`. */
export function ViewSwitcher({ current, onChange }: ViewSwitcherProps) {
  const { t } = useI18n();
  const viewName = useViewName();
  const views = listWidgets();
  if (views.length < 2) return null;

  return (
    <>
      <MenuLabel>{t("lumilio.widgets.view.switcher", "View")}</MenuLabel>
      <MenuRadioGroup value={current} onValueChange={onChange}>
        {views.map(({ type }) => (
          <MenuRadioItem key={type} value={type}>
            {viewName(type)}
          </MenuRadioItem>
        ))}
      </MenuRadioGroup>
    </>
  );
}
