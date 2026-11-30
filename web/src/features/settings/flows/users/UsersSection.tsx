import { Check, TriangleAlert } from "lucide-react";
import { useState } from "react";
import {
  Alert,
  Avatar,
  Badge,
  Button,
  Skeleton,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeaderCell,
  TableRow,
} from "@lumilio/ui";
import { LedgerPage, PageHeader, Section } from "@/components/page";
import { Timestamp } from "@/components/ledger";
import { useAuth } from "@/features/auth";
import { useUsers, type ManagedUserDTO } from "@/features/users";
import { useI18n } from "@/lib/i18n.tsx";
import { avatarSrc } from "../../components/avatarUrl";
import { UserDetailDialog } from "./UserDetailDialog";

/** Settings, Users: every account with its role, state and last sign-in. A row opens the detail. */
export default function UsersSection() {
  const { t } = useI18n();
  const { user } = useAuth();
  const usersQuery = useUsers(100, 0);
  const [selectedId, setSelectedId] = useState<number | null>(null);

  const users = usersQuery.users;
  const selected = users.find((entry) => entry.user_id === selectedId) ?? null;
  const header = <PageHeader title={t("settings.nav.users", "Users")} />;

  if (user?.role !== "admin") {
    return (
      <LedgerPage header={header}>
        <Alert tone="neutral">
          {t("settings.users.adminOnly", "Only administrators can manage users.")}
        </Alert>
      </LedgerPage>
    );
  }

  const nameOf = (entry: ManagedUserDTO) => entry.display_name || entry.username || "User";

  return (
    <LedgerPage header={header}>
      <Section
        label={t("settings.users.listTitle", "User directory")}
        description={t(
          "settings.users.listHint",
          "Select an account to review profile, role, and access settings.",
        )}
      >
        {usersQuery.isLoading ? (
          <div className="flex flex-col gap-2" aria-busy="true">
            <Skeleton className="h-11 w-full" />
            <Skeleton className="h-11 w-full" />
          </div>
        ) : usersQuery.isError ? (
          <Alert
            tone="danger"
            action={
              <Button size="sm" onClick={() => void usersQuery.refetch()}>
                {t("common.retry", "Retry")}
              </Button>
            }
          >
            {t("settings.users.loadError", "Failed to load users.")}
          </Alert>
        ) : users.length === 0 ? (
          <p className="text-body text-fg-muted">
            {t("settings.users.empty", "There are no accounts yet.")}
          </p>
        ) : (
          <Table aria-label={t("settings.users.listTitle", "User directory")}>
            <TableHead>
              <TableRow>
                <TableHeaderCell>{t("settings.users.nameColumn", "Name")}</TableHeaderCell>
                <TableHeaderCell>{t("settings.users.role", "Role")}</TableHeaderCell>
                <TableHeaderCell hideBelow="md">
                  {t("settings.users.status", "Status")}
                </TableHeaderCell>
                <TableHeaderCell hideBelow="lg">
                  {t("settings.users.lastSignIn", "Last sign-in")}
                </TableHeaderCell>
              </TableRow>
            </TableHead>
            <TableBody>
              {users.map((entry) => (
                <TableRow
                  key={entry.user_id}
                  selected={entry.user_id === selectedId}
                  onClick={() => setSelectedId(entry.user_id ?? null)}
                  aria-label={nameOf(entry)}
                >
                  <TableCell>
                    <div className="flex items-center gap-3 py-1">
                      <Avatar
                        name={nameOf(entry)}
                        src={avatarSrc(entry.avatar_asset_id)}
                        size={32}
                      />
                      <div className="flex min-w-0 flex-col">
                        <span className="truncate font-medium">{nameOf(entry)}</span>
                        <span className="truncate text-caption text-fg-muted">
                          {`@${entry.username}`}
                        </span>
                      </div>
                    </div>
                  </TableCell>
                  <TableCell>
                    <Badge>
                      {entry.role === "admin"
                        ? t("settings.users.roleAdmin", "Admin")
                        : t("settings.users.roleUser", "User")}
                    </Badge>
                  </TableCell>
                  <TableCell hideBelow="md">
                    {entry.is_active ? (
                      <Badge variant="plain" icon={<Check />}>
                        {t("settings.users.active", "Active")}
                      </Badge>
                    ) : (
                      <Badge variant="plain" tone="warning" icon={<TriangleAlert />}>
                        {t("settings.users.inactive", "Inactive")}
                      </Badge>
                    )}
                  </TableCell>
                  <TableCell muted hideBelow="lg">
                    <Timestamp
                      value={entry.last_login}
                      absent={t("settings.users.neverLoggedIn", "Never")}
                    />
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        )}
      </Section>

      {selected ? (
        <UserDetailDialog
          key={selected.user_id}
          user={selected}
          isCurrentUser={user.user_id === selected.user_id}
          onClose={() => setSelectedId(null)}
        />
      ) : null}
    </LedgerPage>
  );
}
