import { useEffect, useRef, useState, type ReactNode } from "react";
import { useLocation, useNavigate } from "react-router-dom";
import { Search } from "lucide-react";
import { IconButton, Kbd, type AgentIslandHandle } from "@lumilio/ui";
import { AssistantIsland } from "@/features/lumilio";
import { useI18n } from "@/lib/i18n.tsx";
import { isMusicPath, searchTarget } from "./searchTarget";

const isMac = () => typeof navigator !== "undefined" && /mac|iphone|ipad/i.test(navigator.platform);

/**
 * The one field of the top bar, drawn as the Search / Agent Island.
 * Submitting a search opens Assets with the query in the URL, or Music's
 * track search while inside Music; the island's toggle turns the same field
 * into the assistant's prompt. `Ctrl/Cmd+K` focuses it; below 1024 px it is
 * an icon that expands.
 */
export default function TopSearch({ narrow }: { narrow: boolean }): ReactNode {
  const { t } = useI18n();
  const navigate = useNavigate();
  const { pathname, search } = useLocation();
  const islandRef = useRef<AgentIslandHandle>(null);
  const urlQuery = new URLSearchParams(search).get("q") ?? "";
  const searchable = pathname === "/" || pathname.startsWith("/assets") || isMusicPath(pathname);
  const [value, setValue] = useState(searchable ? urlQuery : "");
  const [expanded, setExpanded] = useState(false);
  const music = isMusicPath(pathname);
  const label = music
    ? t("shell.search.music", "Search music")
    : t("shell.search.assets", "Search assets");

  useEffect(() => {
    if (searchable) setValue(urlQuery);
  }, [searchable, urlQuery]);

  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if ((event.metaKey || event.ctrlKey) && !event.altKey && event.key.toLowerCase() === "k") {
        event.preventDefault();
        if (narrow) setExpanded(true);
        islandRef.current?.focus();
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [narrow]);

  useEffect(() => {
    if (narrow && expanded) islandRef.current?.focus();
  }, [narrow, expanded]);

  const submit = (query: string) => {
    void navigate(searchTarget(pathname, search, query));
    setExpanded(false);
  };

  if (narrow && !expanded) {
    return <IconButton label={label} icon={<Search />} onClick={() => setExpanded(true)} />;
  }

  const island = (
    <AssistantIsland
      ref={islandRef}
      className={narrow ? undefined : "w-90 max-w-full"}
      search={{
        value,
        label,
        onChange: setValue,
        onSubmit: submit,
        hint: narrow ? undefined : <Kbd>{isMac() ? "⌘K" : "Ctrl K"}</Kbd>,
      }}
    />
  );

  return narrow ? (
    <div
      className="absolute inset-0 z-10 flex items-center bg-bg px-4"
      onBlur={(event) => {
        const next = event.relatedTarget as Node | null;
        if (!value && (!next || !event.currentTarget.contains(next))) setExpanded(false);
      }}
      onKeyDown={(event) => {
        if (event.key === "Escape" && !value) setExpanded(false);
      }}
    >
      {island}
    </div>
  ) : (
    island
  );
}
