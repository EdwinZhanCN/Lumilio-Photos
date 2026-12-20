// The account at the foot of the sidebar: who is signed in, appearance,
// sign out (web/src/app/shell/AccountMenu.tsx on nsh).
import { colorScheme, Text } from "nsh";
import { t } from "nsh/i18n";
import { Pressable } from "lumilio-ui";
import { Avatar } from "lumilio-ui/controls";
import { Menu } from "lumilio-ui/overlays";
import { signOut, user } from "../../src/features/auth";
import { assetUrls } from "../../src/lib/assets";
import { setThemePreference, theme } from "../../src/lib/preferences";

export function AccountMenu(props: { navigate: (path: string) => void }) {
  // Read where shown: a component body runs once.
  const name = () => user()?.display_name || user()?.username || t("shell.account.fallbackName");
  const choice = () => (theme().followSystem ? "system" : theme().mode);
  // A long name wraps to a second line rather than losing its end (every
  // username fits in two); a longer display name ends in an ellipsis there,
  // and the button is still named in full.
  return (
    <If when={user()}>
      <Menu
        trigger={
          <Pressable label={name()} onPress={() => undefined} class="min-h-10 flex-row items-center gap-2 rounded-md px-2 py-1.5 hover:bg-hover active:bg-active">
            <Avatar name={name()} src={user()?.avatar_asset_id ? assetUrls.thumbnail(user()!.avatar_asset_id!, "medium") : undefined} size={24} />
            <Text class="min-w-0 flex-1 line-clamp-2 text-sm font-medium text-fg">{name()}</Text>
          </Pressable>
        }
        items={[
          { id: "account", icon: "lucide/user-round", label: t("shell.account.account") },
          { id: "appearance", icon: "lucide/palette", label: t("shell.account.appearance") },
          { id: "light", separatorBefore: true, heading: t("shell.account.theme"), label: t("shell.account.themeLight"), checked: choice() === "light" },
          { id: "dark", label: t("shell.account.themeDark"), checked: choice() === "dark" },
          { id: "system", label: t("shell.account.themeSystem"), checked: choice() === "system" },
          { id: "signOut", separatorBefore: true, icon: "lucide/log-out", label: t("shell.account.signOut") },
        ]}
        onSelect={(id) => {
          if (id === "account") props.navigate("/settings/account");
          else if (id === "appearance") props.navigate("/settings/appearance");
          else if (id === "light" || id === "dark") void setThemePreference({ followSystem: false, mode: id });
          else if (id === "system") void setThemePreference({ followSystem: true, mode: colorScheme() });
          else if (id === "signOut") void signOut().then(() => props.navigate("/login"));
        }}
      />
    </If>
  );
}
