import { useMemo, useState } from "react";
import { Alert, Avatar, Button, Dialog, Field, Input, SegmentedControl, Switch } from "@lumilio/ui";
import { Group, Row } from "@/components/ledger";
import { localizeProblem } from "@/lib/http-commons/problem";
import { useI18n } from "@/lib/i18n.tsx";
import { useMessage } from "@/features/notifications";
import {
  DISPLAY_NAME_HINT,
  DISPLAY_NAME_MAX_LENGTH,
  USERNAME_HINT,
  USERNAME_MAX_LENGTH,
  USERNAME_MIN_LENGTH,
  USERNAME_PATTERN,
  normalizeUsernameInput,
  useAuth,
} from "@/features/auth";
import { useAdminUpdateUser, type ManagedUserDTO } from "@/features/users";
import { AvatarPickerDialog } from "../../components/AvatarPickerDialog";
import { avatarSrc } from "../../components/avatarUrl";
import { createUserEditorState, type UserEditorState } from "../../model/userEditor";
import { ResetAccess } from "./ResetAccess";

interface UserDetailDialogProps {
  user: ManagedUserDTO;
  isCurrentUser: boolean;
  onClose: () => void;
}

/** Profile, role and status of one account, and the way to reset its access. */
export function UserDetailDialog({ user, isCurrentUser, onClose }: UserDetailDialogProps) {
  const { t } = useI18n();
  const showMessage = useMessage();
  const { dispatch } = useAuth();
  const updateUser = useAdminUpdateUser();
  const original = useMemo(() => createUserEditorState(user), [user]);
  const [form, setForm] = useState<UserEditorState>(original);
  const [choosingAvatar, setChoosingAvatar] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const resolvedName = user.display_name || user.username || "User";
  const isDirty =
    form.username !== original.username ||
    form.displayName !== original.displayName ||
    form.avatarAssetId !== original.avatarAssetId ||
    form.role !== original.role ||
    form.isActive !== original.isActive;

  const patch = (next: Partial<UserEditorState>) => setForm((current) => ({ ...current, ...next }));

  const handleSave = async () => {
    if (!user.user_id) return;
    setError(null);
    try {
      const response = await updateUser.mutateAsync({
        params: { path: { id: user.user_id } },
        body: {
          username: form.username,
          display_name: form.displayName,
          avatar_asset_id: form.avatarAssetId,
          role: form.role,
          is_active: form.isActive,
        },
      });
      if (isCurrentUser) dispatch({ type: "SET_USER", payload: response });
      showMessage("success", t("settings.users.saved", "User updated successfully."));
      onClose();
    } catch (cause) {
      setError(localizeProblem(cause, t, t("settings.users.saveError", "Failed to update user.")));
    }
  };

  return (
    <>
      <Dialog
        open
        onOpenChange={(next) => {
          if (!next) onClose();
        }}
        size="md"
        title={resolvedName}
        description={`@${user.username}`}
        dismissible={!updateUser.isPending}
        error={error ? <Alert tone="danger">{error}</Alert> : undefined}
        primaryAction={{
          label: t("settings.users.save", "Save user"),
          form: "user-detail-form",
          pending: updateUser.isPending,
          disabled: !isDirty,
        }}
      >
        <div className="flex flex-col gap-5">
          <form
            id="user-detail-form"
            className="flex flex-col gap-4"
            onSubmit={(event) => {
              event.preventDefault();
              void handleSave();
            }}
          >
            <div className="flex flex-wrap items-center gap-3">
              <Avatar name={resolvedName} src={avatarSrc(form.avatarAssetId)} size={64} />
              <div className="flex flex-wrap gap-2">
                <Button size="sm" onClick={() => setChoosingAvatar(true)}>
                  {form.avatarAssetId
                    ? t("settings.users.changeAvatar", "Change photo")
                    : t("settings.users.chooseAvatar", "Choose photo")}
                </Button>
                {form.avatarAssetId ? (
                  <Button variant="ghost" size="sm" onClick={() => patch({ avatarAssetId: "" })}>
                    {t("settings.users.removeAvatar", "Remove photo")}
                  </Button>
                ) : null}
              </div>
            </div>
            <Field
              label={t("settings.users.username", "Username")}
              hint={t("settings.users.usernameHint", USERNAME_HINT)}
            >
              <Input
                value={form.username}
                onChange={(event) =>
                  patch({ username: normalizeUsernameInput(event.target.value) })
                }
                pattern={USERNAME_PATTERN}
                minLength={USERNAME_MIN_LENGTH}
                maxLength={USERNAME_MAX_LENGTH}
              />
            </Field>
            <Field
              label={t("settings.users.displayName", "Display name")}
              hint={t("settings.users.displayNameHint", DISPLAY_NAME_HINT)}
            >
              <Input
                value={form.displayName}
                onChange={(event) => patch({ displayName: event.target.value })}
                maxLength={DISPLAY_NAME_MAX_LENGTH}
                placeholder={user.username ?? undefined}
              />
            </Field>
            <Field label={t("settings.users.role", "Role")}>
              <SegmentedControl
                value={form.role}
                onValueChange={(next) => patch({ role: next === "admin" ? "admin" : "user" })}
                options={[
                  { value: "user", label: t("settings.users.roleUser", "User") },
                  { value: "admin", label: t("settings.users.roleAdmin", "Admin") },
                ]}
              />
            </Field>
            <Switch
              label={t("settings.users.active", "Active")}
              description={t("settings.users.activeHint", "An inactive account cannot sign in.")}
              checked={form.isActive}
              onCheckedChange={(isActive) => patch({ isActive })}
            />
          </form>

          <Group>
            <Row
              name={t("settings.users.lastLogin", "Last sign-in")}
              action={
                <span className="text-body text-fg-muted">
                  {user.last_login
                    ? new Date(user.last_login).toLocaleDateString()
                    : t("settings.users.neverLoggedIn", "Never")}
                </span>
              }
            />
            <Row
              name={t("settings.users.createdAt", "Created")}
              action={
                <span className="text-body text-fg-muted">
                  {user.created_at
                    ? new Date(user.created_at).toLocaleDateString()
                    : t("common.notAvailable", "N/A")}
                </span>
              }
            />
          </Group>

          <ResetAccess user={user} isCurrentUser={isCurrentUser} />
        </div>
      </Dialog>
      <AvatarPickerDialog
        open={choosingAvatar}
        onOpenChange={setChoosingAvatar}
        scopeId={`photo-picker:user-avatar:${user.user_id ?? "unknown"}`}
        onSelect={(assetId) => {
          patch({ avatarAssetId: assetId });
          setChoosingAvatar(false);
        }}
      />
    </>
  );
}
