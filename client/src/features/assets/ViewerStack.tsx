// A viewer covers the shell, including the sidebar and player. Its wall
// still owns the browse, selection, URL and callbacks while it is pushed.
import { cleanup, context, reduceMotion, signal, untracked } from "nsh";
import type { JSX } from "nsh/jsx-runtime";
import { createNavStack, NavPage, NavStack } from "lumilio-ui/layout";
import { holdDarkScheme } from "../../lib/preferences";

type Page = { render: () => JSX.Element; dismiss: () => void };
const Present = context<((page: Page) => () => void) | null>(null);

export const ViewerEntering = context<() => boolean>(() => false);

export function ViewerStack(props: { children?: JSX.Element }) {
  const stack = createNavStack<Page | null>([null]);
  let current: Page | undefined;
  const show = (page: Page) => {
    let disposed = false;
    let release: (() => void) | undefined;
    // A route may disappear before its deferred push runs.
    queueMicrotask(() => {
      if (disposed) return;
      current = page;
      // Menus and the info map can open before the transition finishes.
      release = holdDarkScheme();
      stack.push(page);
    });
    return () => {
      disposed = true;
      release?.();
      if (current === page) current = undefined;
      if (untracked(stack.routes).includes(page)) stack.remove(page);
    };
  };
  return (
    <NavStack state={stack} class="min-h-0 flex-1">
      {(page) => {
        if (!page)
          return (
            <NavPage animation="none" class="min-h-0 flex-1">
              <Present.Provider value={show}>{props.children}</Present.Provider>
            </NavPage>
          );
        const entering = signal(!reduceMotion());
        return (
          <NavPage
            animation={reduceMotion() ? "none" : "shared"}
            class="min-h-0 flex-1 bg-media-black text-on-media"
            onTransitionStart={({ closing }) => {
              if (!closing) return;
              // Native Back must update the URL before Forward can reopen
              // the page. A URL-driven close already cleared current.
              if (current === page) page.dismiss();
            }}
            onTransitionEnd={({ closing }) => {
              if (closing || current !== page) return;
              entering.set(false);
            }}
          >
            <ViewerEntering.Provider value={entering}>{page.render()}</ViewerEntering.Provider>
          </NavPage>
        );
      }}
    </NavStack>
  );
}

export function ViewerRoute(props: Page) {
  const show = Present();
  if (!show) throw new Error("ViewerRoute requires ViewerStack");
  cleanup(show({ render: props.render, dismiss: props.dismiss }));
  return null;
}
