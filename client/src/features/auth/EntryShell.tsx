// web/'s EntryShell (auth/components/EntryShell.tsx) over the shared Entry
// column: the mark, a header (on first-run screens the step count above a
// display title, elsewhere a page title, then one sentence), then the page's
// content. With it the pieces every signed-out step shares: web/'s
// BrowserSecurityNotice and OneTimeCodeInput. Only the lumilio-ui index, so
// the sign-in screen stays on the first screen's floor (P8).
import { resource, Text, View } from "nsh";
import type { JSX } from "nsh/jsx-runtime";
import { t } from "nsh/i18n";
import { Alert, Field, headingFace, type ControlSize } from "lumilio-ui";
// The page barrel also exports Settings’ SplitView. Keep its dock runtime out of login.
import { EntryColumn } from "../../components/page/EntryColumn";
import { browserCapabilities } from "./state";

export interface EntryShellProps {
  title: string;
  description?: string;
  /** A second line under the description in `fg` (the account a required change is for). */
  detail?: string;
  /** First-run only: the count is a caption above the title and the title is `display`. */
  step?: { current: number; total: number };
  /** First-run screens carry more content than a sign-in form (480 px, not 360). */
  wide?: boolean;
  children?: JSX.Element;
}

export function EntryShell(props: EntryShellProps) {
  return (
    <EntryColumn wide={props.wide} step={props.step?.current}>
      <View web={{ element: "header" }} class="gap-1">
        <If when={props.step}>{(step) => <Text class="text-xs text-fg-subtle">{t("auth.bootstrap.stepCount", { current: step().current, total: step().total })}</Text>}</If>
        <Text role="header" accessibilityLevel={1} class={`${props.step ? "text-2xl" : "text-xl"} ${headingFace()} text-fg`}>
          {props.title}
        </Text>
        <If when={props.description}>
          <Text class="text-sm text-fg-muted">{props.description!}</Text>
        </If>
        <If when={props.detail}>
          <Text class="mt-1 text-sm font-medium text-fg">{props.detail!}</Text>
        </If>
      </View>
      {props.children}
    </EntryColumn>
  );
}

/** The unencrypted-connection warning: nothing over HTTPS or on localhost. */
export function BrowserSecurityNotice() {
  const capabilities = resource(browserCapabilities);
  return (
    <If when={capabilities()?.insecure_transport === true}>
      <Alert tone="warning" title={t("auth.browserSecurity.insecureTitle")}>
        {t("auth.browserSecurity.insecureBody")}
      </Alert>
    </If>
  );
}

/**
 * One numeric field for a one-time code. A pasted code with spaces or dashes
 * keeps only its digits, and a full code completes at once (`onComplete`).
 */
export function OneTimeCodeInput(props: {
  label: string;
  value: string;
  onValueChange: (value: string) => void;
  /** Called once with the code when its last digit arrives, typed or pasted. */
  onComplete?: (value: string) => void;
  /** Return in the field. */
  onSubmit?: () => void;
  error?: string;
  hint?: string;
  required?: boolean;
  autoFocus?: boolean;
  size?: ControlSize;
  length?: number;
}) {
  const length = () => props.length ?? 6;
  return (
    <Field
      label={props.label}
      value={props.value}
      inputMode="numeric"
      autoComplete="one-time-code"
      maxLength={length() * 2}
      autoFocus={props.autoFocus}
      required={props.required}
      size={props.size}
      error={props.error || undefined}
      hint={props.error ? undefined : props.hint}
      onSubmit={props.onSubmit}
      onChange={(raw) => {
        const next = raw.replace(/\D/g, "").slice(0, length());
        const previous = props.value;
        props.onValueChange(next);
        if (next.length === length() && next !== previous) props.onComplete?.(next);
      }}
    />
  );
}
