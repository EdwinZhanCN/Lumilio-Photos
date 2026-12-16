// The account at the foot of the sidebar: who is signed in, appearance,
// sign out (web/src/app/shell/AccountMenu.tsx on nsh).
import { colorScheme, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Avatar } from "lumilio-ui/controls";
import { Menu } from "lumilio-ui/overlays";
import { signOut, user } from "../../src/features/auth";
import { setThemePreference, theme } from "../../src/lib/preferences";

export function AccountMenu(props: { navigate: (path: string) => void }) {
  // Read where shown: a component body runs once.
  const name = () => user()?.display_name || user()?.username || t("shell.account.fallbackName");
  const choice = () => (theme().followSystem ? "system" : theme().mode);
  return (
    <>
      {user() ? (
    <Menu
      trigger={
        <View role="button" accessibilityLabel={name()} class="h-10 flex-row items-center gap-2 rounded-md px-2">
          <Avatar name={name()} size={24} />
          <Text class="text-sm font-medium text-fg">{name()}</Text>
        </View>
      }
      items={[
        { id: "account", label: t("shell.account.account") },
        { id: "appearance", label: t("shell.account.appearance") },
        { id: "light", label: t("shell.account.themeLight"), checked: choice() === "light" },
        { id: "dark", label: t("shell.account.themeDark"), checked: choice() === "dark" },
        { id: "system", label: t("shell.account.themeSystem"), checked: choice() === "system" },
        { id: "signOut", label: t("shell.account.signOut") },
      ]}
      onSelect={(id) => {
        if (id === "account") props.navigate("/settings/account");
        else if (id === "appearance") props.navigate("/settings/appearance");
        else if (id === "light" || id === "dark") void setThemePreference({ followSystem: false, mode: id });
        else if (id === "system") void setThemePreference({ followSystem: true, mode: colorScheme() });
        else if (id === "signOut") void signOut().then(() => props.navigate("/login"));
      }}
    />
      ) : null}
    </>
  );
}
