import { mount, Text, token, View } from "nsh";
import { Window } from "nsh/desktop";

function Samples() {
  return (
    <View class="flex-1 gap-2 bg-bg p-4 text-fg">
      <View testID="small" class="rounded-sm border border-border">
        <Text class="font-medium" style={{ fontSize: token("text-label"), lineHeight: token("text-label--line-height") }}>
          Label
        </Text>
        <Text class="text-xs">Caption</Text>
      </View>
      <View testID="medium" class="rounded-md border border-border">
        <Text class="text-sm">Body</Text>
        <Text class="text-sm font-medium">Strong</Text>
      </View>
      <View testID="large" class="rounded-lg border border-border">
        <Text class="text-base font-semibold">Title</Text>
        <Text class="text-xl font-semibold">Page</Text>
        <Text class="text-2xl font-semibold">Display</Text>
      </View>
    </View>
  );
}

mount(() => <Window id="theme">{Samples}</Window>);
