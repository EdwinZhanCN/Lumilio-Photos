// Toasts on nsh/base's ToastManager, ToastStack and Toast (plan Phase 1 step
// 7). Messages arrive from the app (no product copy here).
import { Toast, ToastManager, ToastStack } from "nsh/base";
import { signal, Text, View } from "nsh";

export type ToastTone = "neutral" | "success" | "danger";

export interface ToastMessage {
  title: string;
  description?: string;
  tone?: ToastTone;
  action?: { label: string; onPress: () => void };
  /** The accessible name of the close button. */
  dismissLabel: string;
}

const toneClass: Record<ToastTone, string> = {
  neutral: "border-border",
  success: "border-success",
  danger: "border-danger",
};

/** One toaster per surface: `show` from anywhere, render `Toaster` once. */
export function createToaster(limit = 3) {
  // Made on the first toast, not here: ToastManager lives in a split part's
  // side module, which loads when one of the part's components (the
  // ToastStack the Toaster renders) is first made. Constructed earlier, at
  // module load, it traps on the web ("null function").
  let made: ToastManager | undefined;
  const managerOf = () => (made ??= new ToastManager());
  // A toast's value crosses into Rust and back as data: functions (an action's
  // onPress) would not survive, so messages stay here, by toast id.
  const messages = new Map<string, ToastMessage>();
  const visible = signal<ReturnType<ToastManager["visible"]>>([], { equals: false });
  let timer: ReturnType<typeof setInterval> | undefined;
  let paused = false;
  let next = 0;

  const sync = () => {
    const manager = managerOf();
    const live = new Set(manager.entries().map((entry) => entry.id));
    for (const id of messages.keys()) if (!live.has(id)) messages.delete(id);
    visible.set(manager.visible(limit));
    if (manager.isEmpty() && timer !== undefined) {
      clearInterval(timer);
      timer = undefined;
    }
  };
  const tick = () => {
    if (managerOf().advance(paused).changed) sync();
  };

  function show(message: ToastMessage, options: { duration?: number } = {}): string {
    const id = `toast${++next}`;
    messages.set(id, message);
    managerOf().push(id, null, { timeout: options.duration ?? 5000 });
    sync();
    timer ??= setInterval(tick, 100);
    return id;
  }

  function dismiss(id: string) {
    if (managerOf().dismiss(id)) sync();
  }

  function Toaster() {
    return (
      <View class="absolute bottom-4 right-4 w-80">
        <ToastStack
          placement="bottomRight"
          onExpandedChange={({ expanded }) => { paused = expanded; }}
          onCancel={() => {
            const newest = visible().at(-1);
            if (newest) dismiss(newest.id);
          }}
        >
          {visible().map((entry) => {
            const message = messages.get(entry.id);
            if (!message) return null;
            return (
              <Toast
                transitionStatus={entry.status}
                accessibilityLabel={message.description ? `${message.title}. ${message.description}` : message.title}
                onDismissRequest={() => dismiss(entry.id)}
                startingClass="opacity-0 translate-y-2"
                endingClass="opacity-0"
                class={`flex-row gap-3 rounded-lg border bg-bg-raised p-3 transition ${toneClass[message.tone ?? "neutral"]}`}
              >
                <View class="flex-1 gap-0.5">
                  <Text class="text-sm font-medium text-fg">{message.title}</Text>
                  {message.description ? <Text class="text-xs text-fg-muted">{message.description}</Text> : null}
                </View>
                {message.action ? (
                  <View role="button" accessibilityLabel={message.action.label} onPress={() => { message.action?.onPress(); dismiss(entry.id); }}>
                    <Text class="text-sm font-medium text-accent-text">{message.action.label}</Text>
                  </View>
                ) : null}
                <View role="button" accessibilityLabel={message.dismissLabel} onPress={() => dismiss(entry.id)}>
                  <Text class="text-sm text-fg-muted">×</Text>
                </View>
              </Toast>
            );
          })}
        </ToastStack>
      </View>
    );
  }

  return { show, dismiss, Toaster };
}
