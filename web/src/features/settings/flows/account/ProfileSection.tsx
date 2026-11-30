import { useEffect, useRef, useState } from "react";
import { Avatar, Badge, Button, Input } from "@lumilio/ui";
import { Section } from "@/components/page";
import { Group, Row } from "@/components/ledger";
import { localizeProblem } from "@/lib/http-commons/problem";
import { useI18n } from "@/lib/i18n.tsx";
import { DISPLAY_NAME_HINT, DISPLAY_NAME_MAX_LENGTH, useAuth } from "@/features/auth";
import { useUpdateMyProfile } from "@/features/users";
import type { components } from "@/lib/http-commons/schema";
import { AvatarPickerDialog } from "../../components/AvatarPickerDialog";
import { avatarSrc } from "../../components/avatarUrl";
import { SaveBar } from "../../components/SaveBar";

type UserDTO = components["schemas"]["dto.UserDTO"];

function isValidUserDTO(value: unknown): value is UserDTO {
  if (!value || typeof value !== "object") return false;
  const candidate = value as UserDTO;
  return typeof candidate.user_id === "number" && Boolean(candidate.username);
}

interface ProfileSectionProps {
  onViewPermissions: () => void;
}

/** The person's own display name, photograph, username and role. */
export function ProfileSection({ onViewPermissions }: ProfileSectionProps) {
  const { t } = useI18n();
  const { user, dispatch } = useAuth();
  const updateProfile = useUpdateMyProfile();

  const [displayName, setDisplayName] = useState(() => user?.display_name ?? "");
  const [avatarAssetId, setAvatarAssetId] = useState(() => user?.avatar_asset_id ?? "");
  const [touched, setTouched] = useState(false);
  const [choosingAvatar, setChoosingAvatar] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [justSaved, setJustSaved] = useState(false);
  const savedTimer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);

  useEffect(() => {
    if (touched) return;
    setDisplayName(user?.display_name ?? "");
    setAvatarAssetId(user?.avatar_asset_id ?? "");
  }, [touched, user?.display_name, user?.avatar_asset_id]);

  useEffect(
    () => () => {
      if (savedTimer.current) clearTimeout(savedTimer.current);
    },
    [],
  );

  if (!user) return null;

  const resolvedName = user.display_name || user.username || "User";
  const role = user.role === "admin" ? "admin" : "user";
  const isDirty =
    touched &&
    (displayName !== (user.display_name ?? "") || avatarAssetId !== (user.avatar_asset_id ?? ""));
  const nameLabel = t("settings.account.displayName", "Display name");

  const reset = () => {
    setTouched(false);
    setDisplayName(user.display_name ?? "");
    setAvatarAssetId(user.avatar_asset_id ?? "");
    setError(null);
    setJustSaved(false);
  };

  const save = async () => {
    if (!isDirty || updateProfile.isPending) return;
    setError(null);
    setJustSaved(false);
    try {
      const response = await updateProfile.mutateAsync({
        body: { display_name: displayName, avatar_asset_id: avatarAssetId },
      });
      if (!isValidUserDTO(response)) {
        setError(
          t(
            "settings.account.invalidProfileResponse",
            "Profile saved, but the server returned an invalid user payload.",
          ),
        );
        return;
      }
      dispatch({ type: "SET_USER", payload: response });
      setTouched(false);
      setJustSaved(true);
      if (savedTimer.current) clearTimeout(savedTimer.current);
      savedTimer.current = setTimeout(() => setJustSaved(false), 2500);
    } catch (cause) {
      setError(
        localizeProblem(cause, t, t("settings.account.saveError", "Failed to update profile.")),
      );
    }
  };

  return (
    <Section
      label={t("settings.account.profileInfo", "Profile")}
      description={t(
        "settings.account.profileInfoHint",
        "Update your display name and avatar. Username and role are managed by administrators.",
      )}
    >
      <Group>
        <Row
          leading={<Avatar name={resolvedName} src={avatarSrc(avatarAssetId)} size={32} />}
          name={resolvedName}
          description={`@${user.username}`}
          action={
            <>
              {avatarAssetId ? (
                <Button
                  variant="ghost"
                  size="sm"
                  onClick={() => {
                    setTouched(true);
                    setAvatarAssetId("");
                  }}
                >
                  {t("settings.account.removeAvatar", "Remove photo")}
                </Button>
              ) : null}
              <Button size="sm" onClick={() => setChoosingAvatar(true)}>
                {avatarAssetId
                  ? t("settings.account.changeAvatar", "Change photo")
                  : t("settings.account.chooseAvatar", "Choose photo")}
              </Button>
            </>
          }
        />
        <Row
          name={nameLabel}
          description={t("settings.account.displayNameHint", DISPLAY_NAME_HINT)}
          action={
            <Input
              size="sm"
              className="w-40 sm:w-56"
              aria-label={nameLabel}
              value={displayName}
              maxLength={DISPLAY_NAME_MAX_LENGTH}
              placeholder={user.username ?? undefined}
              onChange={(event) => {
                setTouched(true);
                setDisplayName(event.target.value);
              }}
            />
          }
        />
        <Row
          name={t("settings.account.username", "Username")}
          action={<span className="font-mono text-mono text-fg-muted">{user.username ?? "—"}</span>}
        />
        <Row
          name={t("settings.account.role", "Role")}
          action={
            <>
              {(user.permissions ?? []).length > 0 ? (
                <Button variant="ghost" size="sm" onClick={onViewPermissions}>
                  {t("settings.account.viewPermissions", "View permissions")}
                </Button>
              ) : null}
              <Badge>
                {role === "admin"
                  ? t("settings.users.roleAdmin", "Admin")
                  : t("settings.users.roleUser", "User")}
              </Badge>
            </>
          }
        />
      </Group>
      <SaveBar
        dirty={isDirty}
        saving={updateProfile.isPending}
        saved={justSaved}
        localizedError={error}
        onSave={() => void save()}
        onReset={reset}
      />
      <AvatarPickerDialog
        open={choosingAvatar}
        onOpenChange={setChoosingAvatar}
        scopeId="photo-picker:account-avatar"
        onSelect={(assetId) => {
          setTouched(true);
          setAvatarAssetId(assetId);
          setChoosingAvatar(false);
        }}
      />
    </Section>
  );
}
