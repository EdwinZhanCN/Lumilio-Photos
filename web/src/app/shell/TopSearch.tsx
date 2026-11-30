import { useEffect, useRef, useState, type FormEvent, type ReactNode } from "react";
import { useLocation, useNavigate } from "react-router-dom";
import { Search } from "lucide-react";
import { IconButton, Input, Kbd } from "@lumilio/ui";
import { useI18n } from "@/lib/i18n.tsx";
import { isMusicPath, searchTarget } from "./searchTarget";

const isMac = () => typeof navigator !== "undefined" && /mac|iphone|ipad/i.test(navigator.platform);

/**
 * The one search field. Submitting opens Assets with the query in the URL, or
 * Music's track search while inside Music. `Ctrl/Cmd+K` focuses it; below
 * 1024 px it is an icon that expands.
 */
export default function TopSearch({ narrow }: { narrow: boolean }): ReactNode {
  const { t } = useI18n();
  const navigate = useNavigate();
  const { pathname, search } = useLocation();
  const inputRef = useRef<HTMLInputElement>(null);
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
        inputRef.current?.focus();
        inputRef.current?.select();
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [narrow]);

  useEffect(() => {
    if (narrow && expanded) inputRef.current?.focus();
  }, [narrow, expanded]);

  const submit = (event: FormEvent) => {
    event.preventDefault();
    void navigate(searchTarget(pathname, search, value));
    setExpanded(false);
  };

  if (narrow && !expanded) {
    return <IconButton label={label} icon={<Search />} onClick={() => setExpanded(true)} />;
  }

  const field = (
    <form role="search" onSubmit={submit} className={narrow ? "w-full" : "w-90 max-w-full"}>
      <Input
        ref={inputRef}
        type="search"
        size="md"
        aria-label={label}
        placeholder={label}
        value={value}
        leadingIcon={<Search />}
        trailing={narrow ? undefined : <Kbd>{isMac() ? "⌘K" : "Ctrl K"}</Kbd>}
        onChange={(event) => setValue(event.target.value)}
        onKeyDown={(event) => {
          if (event.key === "Escape") {
            event.currentTarget.blur();
            setExpanded(false);
          }
        }}
        onBlur={() => {
          if (narrow && !value) setExpanded(false);
        }}
        className="w-full"
      />
    </form>
  );

  return narrow ? (
    <div className="absolute inset-0 z-10 flex items-center bg-bg px-4">{field}</div>
  ) : (
    field
  );
}
