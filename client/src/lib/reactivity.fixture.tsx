// Fixture: does a child created inside an expression that reads one signal
// re-run its body when a prop fed from another signal changes?
import { mount, signal, Text, View } from "nsh";

const loaded = signal(true);
const path = signal("/a");
let bodies = 0;

function Child(props: { path: string }) {
  bodies++;
  return <Text>{`Child ${props.path} bodies ${bodies}`}</Text>;
}

function App() {
  return (
    <View>
      {loaded() ? (() => <Child path={path()} />)() : null}
      <View role="button" accessibilityLabel="Navigate" onPress={() => path.set(path() === "/a" ? "/b" : "/a")}>
        <Text>Navigate</Text>
      </View>
    </View>
  );
}

mount(() => <App />);
