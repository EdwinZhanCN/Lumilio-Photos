import { Input, Select, Tooltip } from "nsh/base";
import { host, mount, signal, Text, UrlScheme, View } from "nsh";
import { Window } from "nsh/desktop";

function App() {
  const language = signal("en");
  const permission = signal("Checking grants");
  async function verifyGrants() {
    const url = new URL(UrlScheme.url() ?? "http://localhost/");
    const server = url.searchParams.get("server");
    if (!server) return;
    const response = await fetch(new URL("/probe", server).href);
    if ((await response.text()) !== "selected origin") throw new Error("Wrong origin");
    try {
      await host.call("probe.unlisted", null);
    } catch (error) {
      if (error instanceof Error && "code" in error && error.code === "ERR_ACCESS_DENIED") {
        permission.set("Grants verified");
        return;
      }
      throw error;
    }
    throw new Error("Unlisted host method allowed");
  }
  verifyGrants().catch((error) => permission.set(String(error)));
  const result = signal("Ready");
  async function request(action: string) {
    try {
      const reply = await host.call(action === "Register" ? "passkeys.register" : "passkeys.authenticate", null);
      result.set(String(reply));
    } catch (error) {
      result.set(String(error));
    }
  }
  return (
    <View style={{ flex: 1, gap: 12 }}>
      <Text role="header" accessibilityLevel={1}>Passkeys</Text>
      <Input accessibilityLabel="Username" autoComplete="username" testID="username" />
      <Select
        accessibilityLabel="Language"
        items={[{ value: "en", title: "English" }, { value: "zh", title: "中文" }]}
        value={language()}
        onChange={({ value }) => language.set(value ?? "en")}
        trigger={<Text>{language() === "en" ? "English" : "中文"}</Text>}
      />
      <Text>{`Language: ${language()}`}</Text>
      {["Register", "Sign in"].map((action) => (
        <View
          role="button"
          accessibilityLabel={action}
          onPress={() => request(action)}
          tooltip={<Tooltip delay={100}><Text>{`Passkey: ${action}`}</Text></Tooltip>}
        >
          <Text>{action}</Text>
        </View>
      ))}
      <Text>{result()}</Text>
      <Text>{permission()}</Text>
    </View>
  );
}

mount(() => <Window id="main">{App}</Window>);
