import { useEffect, useState, type ReactNode } from "react";
import { Outlet, useLocation } from "react-router-dom";
import { Drawer } from "@lumilio/ui";
import { BreadcrumbProvider } from "@/components/breadcrumbs";
import { useAuth } from "@/features/auth";
import { ChatDock } from "@/features/lumilio";
import { UploadDropTarget, UploadTray } from "@/features/upload";
import { MusicPlayerDock, MusicPlayerProvider, useMusicPlayer } from "@/features/music";
import { useI18n } from "@/lib/i18n.tsx";
import NavBar from "@/app/shell/NavBar";
import SideBar from "@/app/shell/SideBar";
import { useNarrow } from "@/app/shell/useNarrow";

/** Shared navigation shell for authenticated application routes. */
export default function AppShellLayout(): ReactNode {
  const { user } = useAuth();
  return (
    <BreadcrumbProvider>
      <MusicPlayerProvider key={user?.user_id} ownerId={user?.user_id}>
        <AppShellContent />
      </MusicPlayerProvider>
    </BreadcrumbProvider>
  );
}

function AppShellContent(): ReactNode {
  const { t } = useI18n();
  const { user } = useAuth();
  const { pathname } = useLocation();
  const { current, isLoading, error } = useMusicPlayer();
  const narrow = useNarrow();
  const [menuOpen, setMenuOpen] = useState(false);
  // The /lumilio board embeds its own dock; everywhere else gets the global
  // agent drawer (launched from the top bar, see AgentDockLauncher).
  const showAgentDock = pathname !== "/lumilio";
  const hasPlayer = Boolean(current || isLoading || error);

  // Choosing a destination closes the narrow-screen drawer.
  useEffect(() => setMenuOpen(false), [pathname]);

  return (
    <UploadDropTarget>
      <div className="grid h-dvh grid-cols-1 bg-bg lg:grid-cols-[220px_minmax(0,1fr)]">
        {narrow ? (
          <Drawer open={menuOpen} onOpenChange={setMenuOpen} side="left" title={t("app.name")}>
            <div className="-mx-4 -mb-4 h-[calc(100%+1rem)] pt-1">
              <SideBar withBrand={false} />
            </div>
          </Drawer>
        ) : (
          <aside
            className={`min-h-0 border-r border-border bg-bg-sunken ${hasPlayer ? "pb-16" : ""}`}
          >
            <SideBar />
          </aside>
        )}
        <div className="flex h-dvh min-h-0 min-w-0 flex-col overflow-hidden">
          <NavBar narrow={narrow} onOpenMenu={() => setMenuOpen(true)} />
          <div
            id="app-scroll-container"
            className={`flex min-h-0 flex-1 flex-col overflow-hidden ${hasPlayer ? "pb-16" : ""}`}
          >
            <div className="min-h-0 flex-1 overflow-hidden">
              <Outlet />
            </div>
          </div>
          <MusicPlayerDock />
          <UploadTray
            bottomOffset={hasPlayer ? 64 : 0}
            historyHref={user?.role === "admin" ? "/settings/processing" : null}
          />
          {showAgentDock && <ChatDock variant="fab" />}
        </div>
      </div>
    </UploadDropTarget>
  );
}
