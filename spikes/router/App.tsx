import { mount, signal, Text, UrlScheme, View } from "nsh";
import { createNavStack, Dialog, NavPage, NavStack } from "nsh/base";
import { Window } from "nsh/desktop";
import { parse, urlOf } from "./router";

const sections = ["assets", "collections", "music", "settings", "other"] as const;
function address(value: string) {
  const url = new URL(value, "https://localhost/");
  const route = parse(url.pathname + url.search + url.hash);
  return route ? urlOf(route) : "Unknown";
}

function sectionOf(path: string) {
  const prefix = path.split(/[/?#]/)[1];
  return !prefix ? "assets" : sections.find((name) => name === prefix) ?? "other";
}

const details = "/assets/42?dialog=info";
const underlying = (path: string) => path === details ? "/assets/42" : path;

function App() {
  const initial = address(UrlScheme.url() ?? "/");
  const dialog = signal(initial === details);
  const active = signal(sectionOf(initial));
  const stacks = sections.map((name) => ({
    name,
    state: createNavStack([name === active() ? underlying(initial) : "/" + name]),
  }));
  const show = (value: string) => {
    const path = address(value);
    const section = sectionOf(path);
    stacks.find((stack) => stack.name === section)?.state.replace(underlying(path));
    dialog.set(path === details);
    active.set(section);
  };
  UrlScheme.on("change", ({ url }) => show(url));
  UrlScheme.on("open", ({ url }) => show(url));
  return (
    <View style={{ flex: 1 }}>
      {["/assets", "/collections", "/music", "/settings", "/assets/42", details].map((path) => (
        <View
          role="button"
          accessibilityLabel={path}
          onPress={() => {
            UrlScheme.setUrl(path, { history: "push" });
            show(path);
          }}
        >
          <Text>{path}</Text>
        </View>
      ))}
      {stacks.map(({ name, state }) => (
        <View style={{ flex: 1, display: active() === name ? "flex" : "none" }}>
          <NavStack state={state} style={{ flex: 1 }}>
            {(path) => <NavPage><Text>{`Route ${path}`}</Text></NavPage>}
          </NavStack>
        </View>
      ))}
      <Dialog
        open={dialog()}
        accessibilityLabel="Asset information"
        animation="none"
        onOpenChange={({ open }) => {
          if (!open && dialog()) {
            dialog.set(false);
            UrlScheme.setUrl(underlying(details), { history: "replace" });
          }
        }}
      >
        <Text>Information for asset 42</Text>
      </Dialog>
    </View>
  );
}
mount(() => <Window id="main">{App}</Window>);
