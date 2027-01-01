// Toasts on nsh/base's ToastManager, ToastStack and Toast (plan Phase 1 step
// 7). Messages arrive from the app (no product copy here).
import { Toast, ToastManager, ToastStack } from "nsh/base";
import { Overlay, signal, Text, View } from "nsh";
import { Button, Icon, IconButton } from "./index";
import { motion } from "./motion";

export type ToastTone = "neutral" | "success" | "danger";

export interface ToastMessage {
  title: string;
  description?: string;
  /** Changes while the message shows, so it is not read out. */
  detail?: () => string;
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
      <Overlay style={{ position: "absolute", top: 0, right: 0, bottom: 0, left: 0, pointerEvents: "box-none" }}>
        <View class="absolute bottom-4 right-4 w-80" style={{ pointerEvents: "box-none" }}>
          <ToastStack
            placement="bottomRight"
            onExpandedChange={({ expanded }) => {
              paused = expanded;
            }}
            onCancel={() => {
              const newest = visible().at(-1);
              if (newest) dismiss(newest.id);
            }}
          >
            <Each of={visible()} key={(entry) => entry.id}>
              {(entry) => {
                const message = () => messages.get(entry().id);
                return (
                  <If when={message()}>
                    {(msg) => (
                      <Toast
                        role={msg().tone === "danger" ? "alert" : "status"}
                        transitionStatus={entry().status}
                        accessibilityLabel={msg().description ? `${msg().title}. ${msg().description}` : msg().title}
                        onDismissRequest={() => dismiss(entry().id)}
                        startingClass="opacity-0 translate-y-2"
                        endingClass="opacity-0"
                        class={`flex-row items-start gap-2 rounded-lg border bg-bg-raised p-3 shadow-md ${motion.toast} ${toneClass[msg().tone ?? "neutral"]}`}
                      >
                        <View class="min-w-0 flex-1 gap-0.5">
                          <Text class="text-sm font-medium text-fg">{msg().title}</Text>
                          <If when={msg().description}>
                            <Text class="text-xs text-fg-muted">{msg().description}</Text>
                          </If>
                          <If when={msg().detail?.()}>
                            <Text class="text-xs tabular-nums text-fg-muted" accessibilityElementsHidden>
                              {msg().detail!()}
                            </Text>
                          </If>
                        </View>
                        <If when={msg().action}>
                          <Button
                            variant="link"
                            size="sm"
                            label={msg().action!.label}
                            onPress={() => {
                              msg().action?.onPress();
                              dismiss(entry().id);
                            }}
                          />
                        </If>
                        <IconButton size="sm" tooltip={false} label={msg().dismissLabel} icon={<Icon name="lucide/x" size={14} />} onPress={() => dismiss(entry().id)} />
                      </Toast>
                    )}
                  </If>
                );
              }}
            </Each>
          </ToastStack>
        </View>
      </Overlay>
    );
  }

  return { show, dismiss, Toaster };
}
