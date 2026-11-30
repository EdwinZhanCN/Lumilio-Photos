import { createContext, useContext, useMemo, type ReactNode } from "react";

/**
 * Default accessible names and built-in copy of the primitives. `@lumilio/ui`
 * never imports i18n: `app` fills this provider from the translation bundle,
 * and the English values below are the fallback outside a provider (tests,
 * the gallery).
 */
export interface UiStrings {
  close: string;
  cancel: string;
  confirm: string;
  loading: string;
  clear: string;
  more: string;
  edit: string;
  save: string;
  required: string;
  noResults: string;
  showPassword: string;
  hidePassword: string;
  previous: string;
  next: string;
  /** "Step {current} of {total}" for a stepped dialog. */
  stepOf: (current: number, total: number) => string;
}

export const defaultUiStrings: UiStrings = {
  close: "Close",
  cancel: "Cancel",
  confirm: "Confirm",
  loading: "Loading",
  clear: "Clear",
  more: "More",
  edit: "Edit",
  save: "Save",
  required: "Required",
  noResults: "No results",
  showPassword: "Show password",
  hidePassword: "Hide password",
  previous: "Previous",
  next: "Next",
  stepOf: (current, total) => `Step ${current} of ${total}`,
};

const UiStringsContext = createContext<UiStrings>(defaultUiStrings);

export function UiStringsProvider({
  strings,
  children,
}: {
  strings: Partial<UiStrings>;
  children: ReactNode;
}) {
  const value = useMemo(() => ({ ...defaultUiStrings, ...strings }), [strings]);
  return <UiStringsContext.Provider value={value}>{children}</UiStringsContext.Provider>;
}

export function useUiStrings(): UiStrings {
  return useContext(UiStringsContext);
}
