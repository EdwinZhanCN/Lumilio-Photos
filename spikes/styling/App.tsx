import { Image, mount, Text, token, View } from "nsh";
import { Window } from "nsh/desktop";

const dot = "data:image/svg+xml;utf8," + encodeURIComponent('<svg xmlns="http://www.w3.org/2000/svg" width="8" height="8"><circle cx="4" cy="4" r="4"/></svg>');

function App() {
  return (
    <View style={{ flex: 1, gap: 8 }}>
      <View testID="cq-parent" class="@container w-full">
        <View testID="cq-child" class="flex-col @md:flex-row">
          <Text>a</Text>
          <Text>b</Text>
        </View>
      </View>
      <View testID="tint-parent" class="text-primary">
        <Image testID="tint-icon" src={dot} class="size-4 tint-current" />
        <Text testID="tint-text">tinted</Text>
      </View>
      <View testID="arb-value" class="w-[123px] h-[45px] bg-[#ff8800]" />
      <View testID="arb-var" class="w-[10px] h-[10px] bg-muted [&:hover]:bg-primary" />
      <View testID="token-gap" class="flex-row gap-(--gap-tile)"><Text>x</Text><Text>y</Text></View>
      <View testID="dur-token" class="transition-opacity duration-(--motion-fast)" />
      <View testID="dur-arb" class="transition-opacity duration-[250ms]" />
      <View testID="dur-std" class="transition-opacity duration-150" />
      <View testID="media" class="bg-media">
        <Text testID="media-text" class="text-on-media">on media</Text>
      </View>
      <View testID="dark-variant" class="size-4 bg-white dark:bg-black" />
      <View testID="dur-style" class="transition-opacity" style={{ transitionDuration: token("motion-fast") }} />
    </View>
  );
}

mount(() => <Window id="main">{App}</Window>);
