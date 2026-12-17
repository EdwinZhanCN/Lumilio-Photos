// web/'s PrimaryRepositoryGate: a signed-in app stays behind the Primary
// Repository until setup created or adopted one. Loaded with import() only
// when setup status says it is missing.
import { t } from "nsh/i18n";
import { PrimarySetupPanel } from "./PrimarySetupPanel";
import { EntryShell } from "../EntryShell";

export function PrimaryRepositoryGate(props: { onCompleted: () => void }) {
  return (
    <EntryShell wide title={t("auth.primarySetup.title")} description={t("auth.primaryRepository.description")}>
      <PrimarySetupPanel variant="gate" onCompleted={props.onCompleted} />
    </EntryShell>
  );
}
