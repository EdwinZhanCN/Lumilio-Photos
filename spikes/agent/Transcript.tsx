import { createRichEditor, Input, RichEditor, TextView } from "nsh/base";
import { Scroll, signal, Text, UrlScheme, View } from "nsh";

// S12 (loaded with import()): a long reply streamed into TextView at about 600 chars/s, with math,
// code, tables and asset cards from a pattern extension; a RichEditor composer.
const section = (i: number) => `## Trip day ${i}

Found **${i * 3} photos** near the lake. Euler still holds: $e^{i\\pi} + 1 = 0$, and the
exposure curve integrates to $$\\int_0^1 x^2\\,dx = \\tfrac{1}{3}$$

- Best frame: [[asset:a${i}x]]
- Runner-up: [[asset:b${i}y]]

| Camera | Shots | Keepers |
|---|---|---|
| X100 | ${i * 7} | ${i * 2} |
| Phone | ${i * 11} | ${i} |

\`\`\`ts
const keepers = assets.filter((a) => a.rating >= ${i % 5});
console.log(keepers.length);
\`\`\`

`;
const warm = new URL(UrlScheme.url() ?? "http://localhost/").searchParams.get("warm") === "1";
const reply = Array.from({ length: 40 }, (_, i) => section(i + 1)).join("");

export function Transcript() {
  const text = signal("");
  const done = signal(false);
  const cards = new Set<string>();
  const cardCount = signal(0);
  const composer = signal("");
  const plain = signal("");
  const editor = createRichEditor();
  setInterval(() => composer.set(`${editor.getText()}|composing=${editor.composing}`), 100);

  function stream() {
    let at = 0;
    const timer = setInterval(() => {
      at = Math.min(reply.length, at + 12);
      text.set(reply.slice(0, at));
      if (at === reply.length) {
        clearInterval(timer);
        done.set(true);
      }
    }, 20);
  }

  return (
    <View style={{ width: 1280, height: 760 }}>
      <Text>{`Agent chars=${text().length}/${reply.length} done=${done()} cards=${cardCount()} composer=${composer()} plain=${plain()}`}</Text>
      <View role="button" accessibilityLabel="Stream" onPress={stream}><Text>Stream</Text></View>
      {warm ? (
        // ?warm=1: a formula and a code block rendered off-screen at start,
        // so their data loads before the first reply needs it.
        <View style={{ position: "absolute", left: -2000, top: 0, width: 400, opacity: 0 }}>
          <TextView markdown={"$x^2$\n\n```ts\nconst a = 1;\n```"} options={{ math: true }} />
        </View>
      ) : null}
      <Scroll testID="transcript" style={{ height: 560 }}>
        <TextView
          markdown={text()}
          options={{ streaming: !done(), math: true }}
          extensions={[{ name: "asset", pattern: "\\[\\[asset:(\\w+)\\]\\]" }]}
          streamingCaret={done() ? undefined : <Text>▍</Text>}
          renderCustom={(node) => {
            const id = node.attributes?.["1"] ?? "?";
            if (!cards.has(id)) {
              cards.add(id);
              queueMicrotask(() => cardCount.set(cards.size));
            }
            return (
              <View testID={`card-${id}`} class="rounded bg-muted px-2">
                <Text>{`Asset ${id}`}</Text>
              </View>
            );
          }}
        />
      </Scroll>
      <Input multiline accessibilityLabel="Plain composer" value={plain()} onChange={({ value }) => plain.set(value)} style={{ height: 40 }} />
      <View testID="composer" style={{ height: 80, borderWidth: 1 }}>
        <RichEditor editor={editor} placeholder="Ask about your library" />
      </View>
    </View>
  );
}

/**
 * Mounted hidden after the first screen: making the components loads their
 * nsh/base parts' side modules (and the math and syntax data), which
 * import() alone does not (S14 follow-up).
 */
export function Warm() {
  const editor = createRichEditor();
  return (
    <View style={{ position: "absolute", left: -4000, top: 0, width: 300, height: 100, opacity: 0 }}>
      <TextView markdown={"$x^2$\n\n```ts\nconst a = 1;\n```"} options={{ math: true }} />
      <RichEditor editor={editor} />
    </View>
  );
}
