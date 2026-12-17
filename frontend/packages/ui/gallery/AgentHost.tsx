import { mount, View } from "nsh";
import { Window } from "nsh/desktop";
import { AgentSpecimen } from "./AgentGallery";

function Host() {
  return (
    <View class="flex-1 bg-bg p-4 text-fg">
      <AgentSpecimen />
    </View>
  );
}

mount(() => <Window id="agent-gallery">{Host}</Window>);
