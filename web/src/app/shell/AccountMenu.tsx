import type { ReactNode } from "react";
import { Link } from "react-router-dom";
import { LogOut, Palette, UserRound } from "lucide-react";
import {
  Avatar,
  Menu,
  MenuItem,
  MenuLabel,
  MenuRadioGroup,
  MenuRadioItem,
  MenuSeparator,
} from "@lumilio/ui";
import { useAuth, useSignOut } from "@/features/auth";
import { assetUrls } from "@/lib/assets/assetUrls";
import { useI18n } from "@/lib/i18n.tsx";
import { useResolvedThemeMode, useThemePreference } from "@/lib/theme";

type ThemeChoice = "light" | "dark" | "system";

/** The account at the foot of the sidebar: who is signed in, appearance, sign out. */
export default function AccountMenu(): ReactNode {
  const { t } = useI18n();
  const { user } = useAuth();
  const signOut = useSignOut();
  const [theme, setTheme] = useThemePreference();
  const resolved = useResolvedThemeMode();
  if (!user) return null;

  const name = user.display_name || user.username || t("shell.account.fallbackName", "Account");
  const choice: ThemeChoice = theme.followSystem ? "system" : theme.mode;
  const chooseTheme = (next: ThemeChoice) =>
    setTheme(
      next === "system"
        ? { followSystem: true, mode: resolved }
        : { followSystem: false, mode: next },
    );

  return (
    <Menu
      side="top"
      align="start"
      trigger={
        <button
          type="button"
          aria-label={name}
          className="flex h-10 w-full min-w-0 cursor-pointer items-center gap-2 rounded-md px-2 text-left text-body font-medium text-fg transition-colors duration-fast hover:bg-hover"
        >
          <Avatar
            name={name}
            size={24}
            src={
              user.avatar_asset_id
                ? assetUrls.getThumbnailUrl(user.avatar_asset_id, "medium")
                : null
            }
          />
          <span className="min-w-0 truncate">{name}</span>
        </button>
      }
    >
      <MenuItem icon={<UserRound />} render={<Link to="/settings/account" />}>
        {t("shell.account.account", "Account")}
      </MenuItem>
      <MenuItem icon={<Palette />} render={<Link to="/settings/appearance" />}>
        {t("shell.account.appearance", "Appearance")}
      </MenuItem>
      <MenuSeparator />
      <MenuLabel>{t("shell.account.theme", "Theme")}</MenuLabel>
      <MenuRadioGroup<ThemeChoice> value={choice} onValueChange={chooseTheme}>
        <MenuRadioItem value="light">{t("shell.account.themeLight", "Light")}</MenuRadioItem>
        <MenuRadioItem value="dark">{t("shell.account.themeDark", "Dark")}</MenuRadioItem>
        <MenuRadioItem value="system">{t("shell.account.themeSystem", "System")}</MenuRadioItem>
      </MenuRadioGroup>
      <MenuSeparator />
      <MenuItem icon={<LogOut />} onSelect={() => void signOut()}>
        {t("shell.account.signOut", "Sign out")}
      </MenuItem>
    </Menu>
  );
}
