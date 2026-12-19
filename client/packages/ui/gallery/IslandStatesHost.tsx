// The island states alone, at the width web's gallery gives them
// (max-w-5xl, px-6), for a side-by-side capture against web's /__ui.
import { mount, Scroll, View } from "nsh";
import { Window } from "nsh/desktop";
import { IslandStates } from "./IslandStates";

function Host() {
  return (
    <Scroll class="flex-1 bg-bg text-fg">
      <View class="w-full max-w-5xl self-center px-6 py-8">
        <IslandStates />
      </View>
    </Scroll>
  );
}

mount(() => <Window id="island-states">{Host}</Window>);
