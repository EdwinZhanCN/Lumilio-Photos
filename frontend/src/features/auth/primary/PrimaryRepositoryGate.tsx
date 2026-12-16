// web/'s PrimaryRepositoryGate: a signed-in app stays behind the Primary
// Repository until setup created or adopted one. Loaded with import() only
// when setup status says it is missing.
import { Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Heading } from "lumilio-ui";
import { PrimarySetupPanel } from "./PrimarySetupPanel";

export function PrimaryRepositoryGate(props: { onCompleted: () => void }) {
  return (
    <View web={{ element: "main" }} class="w-full max-w-2xl gap-4 self-center p-6">
      <Heading level={1}>{t("auth.primarySetup.title")}</Heading>
      <Text class="text-sm text-fg-muted">{t("auth.primaryRepository.description")}</Text>
      <PrimarySetupPanel variant="gate" onCompleted={props.onCompleted} />
    </View>
  );
}
