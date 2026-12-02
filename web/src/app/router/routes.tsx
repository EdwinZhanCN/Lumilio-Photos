import { lazy, type ReactNode } from "react";
import Assets from "@/features/assets/routes/Assets";
import AssetsMissing from "@/features/assets/routes/AssetsMissing";
import AssetsTrash from "@/features/assets/routes/AssetsTrash";
import Manage from "@/features/manage/routes/Manage";
import Albums from "@/features/collections/routes/Albums";
import AlbumDetails from "@/features/collections/routes/AlbumDetails";
import People from "@/features/collections/routes/People";
import Places from "@/features/collections/routes/Places";
import PlaceDetails from "@/features/collections/routes/PlaceDetails";
import Utilities from "@/features/collections/routes/Utilities";
import Duplicates from "@/features/collections/routes/Duplicates";
import Liked from "@/features/collections/routes/Liked";
import UtilityClassifierAlbum from "@/features/collections/routes/UtilityClassifierAlbum";
import Folders from "@/features/collections/routes/Folders";
import FolderDetails from "@/features/collections/routes/FolderDetails";
import Tags from "@/features/collections/routes/Tags";
import TagDetails from "@/features/collections/routes/TagDetails";
import PersonDetails from "@/features/people/routes/PersonDetails";
import { EventDetails, Events } from "@/features/events";
import PublicShare from "@/features/share/routes/PublicShare.tsx";
import SharedLinks from "@/features/share/routes/SharedLinks.tsx";
import LoginPage from "@/features/auth/routes/LoginPage.tsx";
import MFAPage from "@/features/auth/routes/MFAPage.tsx";
import ChangePasswordPage from "@/features/auth/routes/ChangePasswordPage.tsx";
import RequiredPasswordChangePage from "@/features/auth/routes/RequiredPasswordChangePage.tsx";
import RegisterPage from "@/features/auth/routes/RegisterPage.tsx";
import BootstrapWizard from "@/features/auth/routes/BootstrapWizard.tsx";
import { Navigate } from "react-router-dom";
import StoragePage from "./StoragePage";
import {
  RedirectKeepingQuery,
  ServerMonitorRedirect,
  SettingsIndexRedirect,
} from "./legacyRedirects";
import SettingsAreaLayout from "@/app/shell/SettingsAreaLayout";
import Insights from "@/features/collections/routes/Insights";
import Edited from "@/features/collections/routes/Edited";
import Music from "@/features/music/routes/Music";
import MusicTrackDetails from "@/features/music/flows/detail/MusicTrackDetailsFlow";
import MusicAlbumDetails from "@/features/music/flows/detail/MusicAlbumDetailsFlow";
import MusicArtistDetails from "@/features/music/flows/detail/MusicArtistDetailsFlow";
import MusicPlaylistDetails from "@/features/music/flows/detail/MusicPlaylistDetailsFlow";

export type RouteDefinition = {
  path: string;
  element: ReactNode;
  requiredRole?: "admin";
  /** Nested routes rendered in the element's `<Outlet />`. */
  children?: RouteDefinition[];
};

const StudioEditMvp = lazy(() =>
  import("@/features/studio/routes/StudioEditMvp").then((module) => ({
    default: module.StudioEditMvp,
  })),
);
const SettingsAccount = lazy(() => import("@/features/settings/routes/Account"));
const SettingsAppearance = lazy(() => import("@/features/settings/routes/Appearance"));
const SettingsAI = lazy(() => import("@/features/settings/routes/AI"));
const SettingsCloudImport = lazy(() => import("@/features/settings/routes/CloudImport"));
const SettingsUsers = lazy(() => import("@/features/settings/routes/Users"));
const SettingsServer = lazy(() => import("@/features/settings/routes/Server"));
const SettingsAbout = lazy(() => import("@/features/settings/routes/About"));
const Processing = lazy(() => import("@/features/monitor/routes/Processing"));
const LumenIntelligence = lazy(() => import("@/features/monitor/routes/LumenIntelligence"));
const MapView = lazy(() => import("@/features/collections/routes/MapView"));
const Pinboard = lazy(() => import("@/features/lumilio/routes/Pinboard"));

export const publicRoutes: RouteDefinition[] = [
  {
    path: "/login",
    element: <LoginPage />,
  },
  {
    path: "/register",
    element: <RegisterPage />,
  },
  {
    path: "/password-change-required",
    element: <RequiredPasswordChangePage />,
  },
];

// shareRoutes are rendered outside BootstrapGate (see AppRouter.tsx) so a
// recipient hitting a public share link is never redirected through
// first-run setup or forced to authenticate.
export const shareRoutes: RouteDefinition[] = [
  {
    path: "/s/:token",
    element: <PublicShare />,
  },
  {
    path: "/s/:token/:assetId",
    element: <PublicShare />,
  },
];

export const bootstrapRoutes: RouteDefinition[] = [
  {
    path: "/bootstrap",
    element: <BootstrapWizard />,
  },
  {
    path: "/bootstrap/register",
    element: <Navigate to="/bootstrap" replace />,
  },
];

export const protectedStandaloneRoutes: RouteDefinition[] = [
  {
    path: "/mfa",
    element: <MFAPage />,
  },
  {
    path: "/change-password",
    element: <ChangePasswordPage />,
  },
];

export const appRoutes: RouteDefinition[] = [
  { path: "/storage/:repositoryId/missing", element: <AssetsMissing />, requiredRole: "admin" },
  {
    path: "/storage/:repositoryId/missing/:assetId",
    element: <AssetsMissing />,
    requiredRole: "admin",
  },
  { path: "/storage/:repositoryId/trash", element: <AssetsTrash />, requiredRole: "admin" },
  {
    path: "/storage/:repositoryId/trash/:assetId",
    element: <AssetsTrash />,
    requiredRole: "admin",
  },
  // Assets is the home page; there is no dashboard.
  {
    path: "/",
    element: <Assets />,
  },
  // Lumen Intelligence is a view of the collection, not a setting: it has its
  // own sidebar entry. Its capability switches live in Settings → AI.
  { path: "/lumen", element: <LumenIntelligence />, requiredRole: "admin" },
  // Settings is one area with its own sub-navigation. Administration (Storage,
  // Processing, AI, Users) lives inside it.
  {
    path: "/settings",
    element: <SettingsAreaLayout />,
    children: [
      { path: "", element: <SettingsIndexRedirect /> },
      { path: "account", element: <SettingsAccount /> },
      { path: "appearance", element: <SettingsAppearance /> },
      { path: "storage", element: <StoragePage />, requiredRole: "admin" },
      { path: "processing", element: <Processing />, requiredRole: "admin" },
      { path: "ai", element: <SettingsAI />, requiredRole: "admin" },
      { path: "cloud-import", element: <SettingsCloudImport /> },
      { path: "users", element: <SettingsUsers />, requiredRole: "admin" },
      { path: "server", element: <SettingsServer /> },
      { path: "about", element: <SettingsAbout /> },
    ],
  },
  // The Collections hub is retired: the sidebar lists collections directly.
  {
    path: "/collections",
    element: <RedirectKeepingQuery to="/collections/albums" />,
  },
  {
    path: "/collections/utilities/insights",
    element: <Insights />,
  },
  {
    path: "/collections/utilities/edited",
    element: <Edited />,
  },
  {
    path: "/music",
    element: <Music />,
  },
  {
    path: "/music/tracks/:trackId",
    element: <MusicTrackDetails />,
  },
  {
    path: "/music/albums/:albumId",
    element: <MusicAlbumDetails />,
  },
  {
    path: "/music/artists/:artistId",
    element: <MusicArtistDetails />,
  },
  {
    path: "/music/playlists/:playlistId",
    element: <MusicPlaylistDetails />,
  },
  {
    path: "/collections/albums",
    element: <Albums />,
  },
  {
    path: "/collections/events",
    element: <Events />,
  },
  {
    path: "/collections/events/:eventId",
    element: <EventDetails />,
  },
  {
    path: "/collections/events/:eventId/:assetId",
    element: <EventDetails />,
  },
  {
    path: "/collections/map",
    element: <MapView />,
  },
  {
    path: "/collections/places",
    element: <Places />,
  },
  {
    path: "/collections/places/:placeKey",
    element: <PlaceDetails />,
  },
  {
    path: "/collections/places/:placeKey/:assetId",
    element: <PlaceDetails />,
  },
  {
    path: "/collections/people",
    element: <People />,
  },
  {
    path: "/collections/utilities",
    element: <Utilities />,
  },
  {
    path: "/collections/utilities/duplicates",
    element: <Duplicates />,
  },
  {
    path: "/collections/utilities/:classifierSlug",
    element: <UtilityClassifierAlbum />,
  },
  {
    path: "/collections/utilities/:classifierSlug/:assetId",
    element: <UtilityClassifierAlbum />,
  },
  {
    path: "/collections/folders",
    element: <Folders />,
  },
  {
    path: "/collections/folders/:folderKey",
    element: <FolderDetails />,
  },
  {
    path: "/collections/folders/:folderKey/:assetId",
    element: <FolderDetails />,
  },
  {
    path: "/collections/tags",
    element: <Tags />,
  },
  {
    path: "/collections/tags/:tagKey",
    element: <TagDetails />,
  },
  {
    path: "/collections/tags/:tagKey/:assetId",
    element: <TagDetails />,
  },
  {
    path: "/collections/trash",
    element: <AssetsTrash />,
  },
  {
    path: "/collections/trash/:assetId",
    element: <AssetsTrash />,
  },
  {
    path: "/collections/liked",
    element: <Liked />,
  },
  {
    path: "/collections/liked/:assetId",
    element: <Liked />,
  },
  {
    path: "/collections/pinboard",
    element: <Pinboard />,
  },
  {
    path: "/collections/shared-links",
    element: <SharedLinks />,
  },
  {
    path: "/collections/:albumId",
    element: <AlbumDetails />,
  },
  {
    path: "/collections/:albumId/:assetId",
    element: <AlbumDetails />,
  },
  {
    path: "/people/:personId",
    element: <PersonDetails />,
  },
  {
    path: "/people/:personId/:assetId",
    element: <PersonDetails />,
  },
  {
    path: "/assets",
    element: <Assets />,
  },
  {
    path: "/assets/:assetId",
    element: <Assets />,
  },
  {
    path: "/upload",
    element: <Manage />,
  },
  {
    path: "/studio",
    element: <StudioEditMvp />,
  },
  // Retired URLs keep resolving.
  {
    path: "/server-monitor",
    element: <ServerMonitorRedirect />,
  },
  {
    path: "/storage",
    element: <RedirectKeepingQuery to="/settings/storage" />,
  },
  {
    path: "/lumilio",
    element: <RedirectKeepingQuery to="/collections/pinboard" />,
  },
];
