import { useEffect, useId, useRef, useState, type KeyboardEvent } from "react";
import { Spinner } from "../button/Spinner";
import { cx } from "../cx";

export interface InlineEditProps {
  value: string;
  /** Persist the new value. A rejection keeps editing and shows its message. */
  onCommit: (next: string) => void | Promise<void>;
  "aria-label": string;
  placeholder?: string;
  /** Return a message to refuse the value, or null to accept it. */
  validate?: (next: string) => string | null;
  disabled?: boolean;
  className?: string;
}

// Display and editor share these metrics so entering edit mode shifts nothing.
const frame =
  "flex h-8 w-full min-w-0 items-center gap-2 rounded-md border px-2 text-body text-fg";

/** Change one short value where it is shown. */
export function InlineEdit({
  value,
  onCommit,
  "aria-label": ariaLabel,
  placeholder,
  validate,
  disabled,
  className,
}: InlineEditProps) {
  const [editing, setEditing] = useState(false);
  const [draft, setDraft] = useState(value);
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<{ message: string } | null>(null);
  const busy = useRef(false);
  const settled = useRef(false);
  const restoreFocus = useRef(false);
  const displayRef = useRef<HTMLButtonElement>(null);
  const inputRef = useRef<HTMLInputElement>(null);
  const base = useId();
  const errorId = `${base}-error`;
  const valueId = `${base}-value`;

  useEffect(() => {
    if (editing) {
      inputRef.current?.focus();
      inputRef.current?.select();
    } else if (restoreFocus.current) {
      restoreFocus.current = false;
      displayRef.current?.focus();
    }
  }, [editing]);

  const begin = () => {
    if (disabled) return;
    settled.current = false;
    setDraft(value);
    setError(null);
    setEditing(true);
  };

  const finish = (refocus: boolean) => {
    settled.current = true;
    restoreFocus.current = refocus;
    setError(null);
    setEditing(false);
  };

  const commit = async (refocus: boolean) => {
    if (busy.current || settled.current) return;
    if (draft === value) {
      finish(refocus);
      return;
    }
    const message = validate?.(draft) ?? null;
    if (message) {
      setError({ message });
      return;
    }
    busy.current = true;
    setPending(true);
    setError(null);
    try {
      await onCommit(draft);
      busy.current = false;
      setPending(false);
      finish(refocus);
    } catch (failure) {
      busy.current = false;
      setPending(false);
      setError({ message: failure instanceof Error ? failure.message : "" });
      // Disabling the input dropped focus; keep editing where the person was.
      requestAnimationFrame(() => inputRef.current?.focus());
    }
  };

  const onKeyDown = (event: KeyboardEvent<HTMLInputElement>) => {
    if (event.key === "Enter") {
      event.preventDefault();
      void commit(true);
    } else if (event.key === "Escape") {
      event.preventDefault();
      event.stopPropagation();
      finish(true);
    }
  };

  if (!editing) {
    return (
      <button
        ref={displayRef}
        type="button"
        disabled={disabled}
        aria-label={ariaLabel}
        aria-describedby={valueId}
        onClick={begin}
        onKeyDown={(event) => {
          if (event.key === "F2") {
            event.preventDefault();
            begin();
          }
        }}
        className={cx(
          frame,
          "cursor-text border-transparent text-left transition-[background-color] duration-fast ease-enter",
          "hover:bg-hover disabled:cursor-default disabled:opacity-50",
          className,
        )}
      >
        <span id={valueId} className={cx("min-w-0 flex-1 truncate", !value && "text-fg-faint")}>
          {value || placeholder}
        </span>
      </button>
    );
  }

  return (
    <div className={cx("flex min-w-0 flex-col gap-1", className)}>
      <div
        className={cx(
          frame,
          "bg-bg has-[:focus-visible]:outline-2 has-[:focus-visible]:outline-offset-2 has-[:focus-visible]:outline-accent",
          error ? "border-danger" : "border-border-strong",
        )}
      >
        <input
          ref={inputRef}
          value={draft}
          disabled={pending}
          placeholder={placeholder}
          aria-label={ariaLabel}
          aria-invalid={error ? true : undefined}
          aria-describedby={error ? errorId : undefined}
          onChange={(event) => {
            setDraft(event.target.value);
            if (error) setError(null);
          }}
          onKeyDown={onKeyDown}
          onBlur={() => void commit(false)}
          className="min-w-0 flex-1 bg-transparent text-body text-fg outline-none placeholder:text-fg-faint disabled:opacity-50"
        />
        {pending ? <Spinner /> : null}
      </div>
      {error?.message ? (
        <p id={errorId} className="text-caption text-danger">
          {error.message}
        </p>
      ) : null}
    </div>
  );
}
