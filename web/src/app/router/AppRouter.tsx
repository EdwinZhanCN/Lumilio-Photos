import { lazy, Suspense, type ReactNode } from "react";
import { BrowserRouter, Outlet, Route, Routes } from "react-router-dom";
import { BootstrapGate, PrimaryRepositoryGate, ProtectedRoute, RoleRoute } from "@/features/auth";
import { WorkerProvider } from "@/contexts/WorkerProvider";
import { UploadProvider } from "@/features/upload";
import AppShellLayout from "@/app/shell/AppShellLayout";
import NotFound from "@/app/router/NotFound";
import RouteLoadingFallback from "@/app/router/RouteLoadingFallback";
import {
  appRoutes,
  type RouteDefinition,
  bootstrapRoutes,
  protectedStandaloneRoutes,
  publicRoutes,
  shareRoutes,
} from "@/app/router/routes";

// The primitive gallery is a DEV-only review surface (UI system plan, D4). The
// static `import.meta.env.DEV` test removes the import from production builds.
const UiGallery = import.meta.env.DEV ? lazy(() => import("@lumilio/ui/gallery")) : null;

function renderAppRoute(route: RouteDefinition): ReactNode {
  const element = (
    <RoleRoute requiredRole={route.requiredRole} fallback={<NotFound />}>
      <Suspense fallback={<RouteLoadingFallback />}>{route.element}</Suspense>
    </RoleRoute>
  );
  if (route.path === "") return <Route key="index" index element={element} />;
  return (
    <Route key={route.path} path={route.path} element={element}>
      {route.children?.map(renderAppRoute)}
    </Route>
  );
}

/** Owns route registration and the gates/providers attached to route groups. */
export default function AppRouter(): ReactNode {
  return (
    <BrowserRouter>
      <Routes>
        {/* Public share routes render outside BootstrapGate:
            a recipient with a valid token must never be redirected
            through first-run setup or forced to authenticate. */}
        {UiGallery ? (
          <Route
            path="/__ui"
            element={
              <Suspense fallback={null}>
                <UiGallery />
              </Suspense>
            }
          />
        ) : null}
        {shareRoutes.map((route) => (
          <Route key={route.path} path={route.path} element={route.element} />
        ))}
        <Route
          element={
            <BootstrapGate>
              <Outlet />
            </BootstrapGate>
          }
        >
          {publicRoutes.map((route) => (
            <Route key={route.path} path={route.path} element={route.element} />
          ))}
          {bootstrapRoutes.map((route) => (
            <Route key={route.path} path={route.path} element={route.element} />
          ))}
          {protectedStandaloneRoutes.map((route) => (
            <Route
              key={route.path}
              path={route.path}
              element={<ProtectedRoute>{route.element}</ProtectedRoute>}
            />
          ))}
          <Route
            element={
              <ProtectedRoute>
                <PrimaryRepositoryGate>
                  <WorkerProvider preload={["hash"]}>
                    <UploadProvider>
                      <AppShellLayout />
                    </UploadProvider>
                  </WorkerProvider>
                </PrimaryRepositoryGate>
              </ProtectedRoute>
            }
          >
            {appRoutes.map(renderAppRoute)}
          </Route>
        </Route>
        {/* Keep the catch-all outside setup and authentication gates so an
            unknown URL always explains itself instead of redirecting. */}
        <Route path="*" element={<NotFound />} />
      </Routes>
    </BrowserRouter>
  );
}
