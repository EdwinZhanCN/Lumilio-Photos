import { AudioPlayer, mount, signal, Text, View, Video, type VideoRef } from "nsh";
import { Window } from "nsh/desktop";

// S11: progressive seeking in a long WebM, and an AudioPlayer queue.
const tracks = ["/media/t0.webm", "/media/t1.webm", "/media/t2.webm"];

function Button(props: { label: string; onPress: () => void }) {
  return (
    <View role="button" accessibilityLabel={props.label} onPress={props.onPress} style={{ padding: 8 }}>
      <Text>{props.label}</Text>
    </View>
  );
}

function App() {
  let video: VideoRef | undefined;
  const paused = signal(true);
  const time = signal(0);
  const duration = signal(0);
  const buffering = signal(false);
  const failure = signal("");
  const audio = signal("idle");
  const gaps = signal<number[]>([]);

  function queue() {
    const players = tracks.map((src) => new AudioPlayer(src));
    let ended = 0;
    players.forEach((player, i) => {
      player.on("end", () => {
        ended = Date.now();
        const next = players[i + 1];
        if (!next) return audio.set("done");
        next.play().then(() => {
          // Wait for the first progress of the next track: sound has started.
          const off = next.on("progress", () => {
            off();
            gaps.set([...gaps(), Date.now() - ended]);
          });
        });
        audio.set(`track${i + 1}`);
      });
    });
    players[1].preload();
    players[2].preload();
    players[0].play().then(() => audio.set("track0"), (e: { code?: string }) => audio.set(`error:${e.code}`));
  }

  return (
    <View style={{ width: 1280, height: 760 }}>
      <Text>
        {`Media t=${time().toFixed(1)} d=${duration().toFixed(0)} buffering=${buffering()} paused=${paused()} ` +
          `failure=${failure()} audio=${audio()} gaps=${gaps().join(",")}`}
      </Text>
      <View style={{ flexDirection: "row" }}>
        <Button label="Play" onPress={() => paused.set(false)} />
        <Button label="Seek 50" onPress={() => video?.seek(duration() * 0.5)} />
        <Button label="Seek 90" onPress={() => video?.seek(duration() * 0.9)} />
        <Button label="Seek 10" onPress={() => video?.seek(duration() * 0.1)} />
        <Button label="Queue" onPress={queue} />
      </View>
      <Video
        ref={(node) => { video = node; }}
        testID="video"
        src="/media/long.webm"
        paused={paused()}
        muted
        style={{ width: 640, height: 360 }}
        onProgress={(e) => { time.set(e.currentTime); duration.set(e.duration); }}
        onBuffer={(e) => buffering.set(e.isBuffering)}
        onError={(e) => failure.set(e.code ?? e.message)}
      />
    </View>
  );
}

mount(() => <Window id="main">{App}</Window>);
