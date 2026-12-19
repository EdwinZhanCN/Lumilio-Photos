import { List, mount, signal, Text, View, type ListRef, type ReadonlyListSource } from "nsh";
import { Window } from "nsh/desktop";
import { Timeline } from "lumilio-timeline";

const width = 1280;
const grid = new Timeline(100_000, width);
const source: ReadonlyListSource<number[]> = {
  length: grid.length,
  at: (index) => grid.at(index),
};

function App() {
  let list: ListRef;
  const selection = signal({ count: 0 });
  const selected = (id: number) => selection().count > 0 && grid.selected(id);
  return (
    <View style={{ flex: 1, width }}>
      <View style={{ flexDirection: "row", gap: 16 }}>
        <Text>{`Selected ${selection().count}`}</Text>
        {[0, 0.5, 1].map((fraction) => (
          <View
            role="button"
            accessibilityLabel={`Jump ${fraction}`}
            onPress={() => list.scrollToIndex({ index: grid.scrub(fraction), animated: false })}
          >
            <Text>Jump {fraction}</Text>
          </View>
        ))}
      </View>
      <List
        ref={(node) => { list = node; }}
        each={source}
        testID="timeline"
        style={{ flex: 1 }}
        estimatedItemSize={190}
        stickyHeaderIndices={grid.headers()}
        keyExtractor={(_, index) => String(index)}
      >
        {(row, index) => (
          <View
            style={{ height: row()[0], flexDirection: "row", gap: 2 }}
            onStartShouldSetResponder={() => row()[1] === 2}
            onResponderGrant={(e) => {
              selection.set({ count: grid.drag(index(), e.locationX, e.locationY, true) });
            }}
            onResponderMove={(e) => {
              selection.set({ count: grid.drag(index(), e.locationX, e.locationY, false) });
            }}
          >
            {row()[1] < 2 ? (
              <Text>{row()[1] === 0 ? "Month" : "Day"} {row()[2]}</Text>
            ) : (
              row().slice(3).map((size, i) => (
                <View
                  class={selected(row()[2] + i) ? "bg-primary" : "bg-muted"}
                  style={{ width: size, height: row()[0] - 2 }}
                >
                  <Text>{String(row()[2] + i)}</Text>
                </View>
              ))
            )}
          </View>
        )}
      </List>
    </View>
  );
}

mount(() => <Window id="main">{App}</Window>);
