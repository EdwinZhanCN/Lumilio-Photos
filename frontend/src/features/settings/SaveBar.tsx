// The commit row of a draft form (mirrors web/src/features/settings/components/SaveBar.tsx):
// idle, dirty, submitting, failed with the localized Problem, saved. Built
// from buttons; it never floats over content. One ink button per surface.
import { cleanup, signal, Text, View } from "nsh";
import type { JSX } from "nsh/jsx-runtime";
import { t } from "nsh/i18n";
import { Alert, Button, Icon } from "lumilio-ui";
import { localizeAPIProblem } from "../../lib/problem";

/**
 * web/'s `justSaved` (useDraftSettings, ProfileSection): "Changes saved" shows
 * after a save and goes 2.5 s later, or at the next edit. Call `flash` after
 * the save's await and `clear` from an edit's handler.
 */
export function savedFlag() {
  const saved = signal(false);
  let timer: ReturnType<typeof setTimeout> | undefined;
  cleanup(() => clearTimeout(timer));
  return {
    saved,
    flash() {
      clearTimeout(timer);
      saved.set(true);
      timer = setTimeout(() => saved.set(false), 2500);
    },
    clear() {
      clearTimeout(timer);
      saved.set(false);
    },
  };
}

export interface SaveBarProps {
  dirty: boolean;
  saving: boolean;
  /** The last save succeeded and nothing has changed since. */
  saved?: boolean;
  /** Already localized failure copy owned by the caller. */
  localizedError?: string | null;
  /** A structured API Problem, localized here. */
  error?: unknown;
  canSave?: boolean;
  onSave: () => void;
  onReset: () => void;
  saveLabel?: string;
  /** A quiet action beside Reset, such as "Validate connection". */
  extra?: JSX.Element;
}

export function SaveBar(props: SaveBarProps) {
  const failure = () => props.localizedError ?? (props.error ? localizeAPIProblem(props.error, t("settings.section.saveFailed")) : null);
  return (
    <View class="gap-2">
      <If when={failure()}>{(text) => <Alert tone="danger">{text()}</Alert>}</If>
      <View class="flex-row flex-wrap items-center gap-2">
        <View role="status" accessibilityLiveRegion="polite" class="min-w-0 flex-1 flex-row items-center gap-1.5">
          <If when={props.saved && !props.dirty}>
            <View class="text-fg-muted">
              <Icon name="lucide/check" size={14} />
            </View>
            <Text class="text-xs text-fg-muted">{t("settings.section.saved")}</Text>
          </If>
          <If when={props.dirty}>
            <Text class="text-xs text-fg-muted">{t("settings.section.unsaved")}</Text>
          </If>
        </View>
        {props.extra ?? null}
        <Button variant="ghost" label={t("settings.section.reset")} disabled={!props.dirty || props.saving} onPress={props.onReset} />
        <Button variant="primary" label={props.saveLabel ?? t("settings.section.save")} pending={props.saving} disabled={!(props.canSave ?? props.dirty)} onPress={props.onSave} />
      </View>
    </View>
  );
}
